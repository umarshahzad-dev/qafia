import {
	type AIJobCompletedEvent,
	type Notification,
	normalizeApiBaseUrl,
} from "@qafia/api-client";
import { useQueryClient } from "@tanstack/react-query";
import {
	type ReactNode,
	createContext,
	useCallback,
	useContext,
	useEffect,
	useMemo,
	useRef,
	useState,
} from "react";
import { useAuth } from "./auth";
import { useApiClient } from "./providers";

export type SSEConnectionStatus = "disconnected" | "connecting" | "connected";

export type AIJobCompletedListener = (event: AIJobCompletedEvent) => void;

export interface SSEContextValue {
	connectionStatus: SSEConnectionStatus;
	unreadCount: number;
	setUnreadCount: (count: number) => void;
	subscribeAIJobCompleted: (listener: AIJobCompletedListener) => () => void;
}

const SSEContext = createContext<SSEContextValue | null>(null);

const BACKOFF_BASE_MS = 1000;
const BACKOFF_MAX_MS = 30000;

export function formatUnreadBadge(count: number): string | null {
	if (!Number.isFinite(count) || count <= 0) {
		return null;
	}
	if (count > 99) {
		return "99+";
	}
	return String(Math.floor(count));
}

function isTabHidden(): boolean {
	return (
		typeof document !== "undefined" && document.visibilityState === "hidden"
	);
}

function isBrowserOffline(): boolean {
	return typeof navigator !== "undefined" && navigator.onLine === false;
}

function parseSSEPayload<T>(raw: unknown): T | null {
	if (typeof raw !== "string" || raw.trim().length === 0) {
		return null;
	}
	try {
		return JSON.parse(raw) as T;
	} catch {
		return null;
	}
}

export interface SSEProviderProps {
	children: ReactNode;
	disableSSE?: boolean;
	apiBaseUrl?: string;
}

export function SSEProvider({
	children,
	disableSSE = false,
	apiBaseUrl,
}: SSEProviderProps) {
	const apiClient = useApiClient();
	const queryClient = useQueryClient();
	const { status, user } = useAuth();

	const [connectionStatus, setConnectionStatus] =
		useState<SSEConnectionStatus>("disconnected");
	const [unreadCount, setUnreadCountState] = useState(0);

	const listenersRef = useRef(new Set<AIJobCompletedListener>());
	const seenNotificationIdsRef = useRef(new Set<string>());
	const eventSourceRef = useRef<EventSource | null>(null);
	const reconnectTimerRef = useRef<number | null>(null);
	const attemptRef = useRef(0);

	const resolvedBaseOrigin = useMemo(
		() =>
			normalizeApiBaseUrl(
				apiBaseUrl ??
					import.meta.env.VITE_API_BASE_URL ??
					"http://localhost:8080/api/v1",
			),
		[apiBaseUrl],
	);

	const setUnreadCount = useCallback((next: number) => {
		const normalized = Number.isFinite(next)
			? Math.max(0, Math.floor(next))
			: 0;
		setUnreadCountState(normalized);
	}, []);

	const subscribeAIJobCompleted = useCallback(
		(listener: AIJobCompletedListener) => {
			listenersRef.current.add(listener);
			return () => {
				listenersRef.current.delete(listener);
			};
		},
		[],
	);

	const userId = status === "authenticated" && user ? user.id : null;

	useEffect(() => {
		function cleanupStream() {
			if (reconnectTimerRef.current !== null) {
				window.clearTimeout(reconnectTimerRef.current);
				reconnectTimerRef.current = null;
			}
			if (eventSourceRef.current) {
				eventSourceRef.current.close();
				eventSourceRef.current = null;
			}
		}

		if (!userId || disableSSE) {
			cleanupStream();
			attemptRef.current = 0;
			seenNotificationIdsRef.current.clear();
			setConnectionStatus("disconnected");
			if (!userId) {
				setUnreadCountState(0);
			}
			return;
		}

		let cancelled = false;

		async function fetchInitialUnreadCount() {
			if (typeof apiClient.GET !== "function") {
				return;
			}
			try {
				const result = await apiClient.GET("/api/v1/notifications", {
					params: { query: { limit: 1 } },
				});
				if (
					!cancelled &&
					result.data &&
					typeof result.data.unreadCount === "number"
				) {
					setUnreadCountState(Math.max(0, Math.floor(result.data.unreadCount)));
				}
			} catch {
				// Non-fatal: unread count will sync when notifications are opened or events arrive.
			}
		}

		function scheduleReconnect() {
			if (cancelled || isTabHidden() || isBrowserOffline()) {
				setConnectionStatus("disconnected");
				return;
			}
			if (reconnectTimerRef.current !== null) {
				return;
			}
			const delay = Math.min(
				BACKOFF_MAX_MS,
				BACKOFF_BASE_MS * 2 ** attemptRef.current,
			);
			attemptRef.current += 1;
			setConnectionStatus("disconnected");
			reconnectTimerRef.current = window.setTimeout(() => {
				reconnectTimerRef.current = null;
				void connectStream();
			}, delay);
		}

		async function connectStream() {
			if (
				cancelled ||
				disableSSE ||
				typeof EventSource === "undefined" ||
				typeof apiClient.POST !== "function" ||
				isTabHidden() ||
				isBrowserOffline()
			) {
				return;
			}

			if (eventSourceRef.current) {
				eventSourceRef.current.close();
				eventSourceRef.current = null;
			}
			setConnectionStatus("connecting");

			try {
				const ticketResult = await apiClient.POST("/api/v1/events/ticket");
				if (cancelled) {
					return;
				}
				const ticket = ticketResult.data?.data?.ticket;
				if (!ticket || ticketResult.error !== undefined) {
					scheduleReconnect();
					return;
				}

				const streamUrl = `${resolvedBaseOrigin}/api/v1/events/stream?ticket=${encodeURIComponent(ticket)}`;
				const es = new EventSource(streamUrl);
				eventSourceRef.current = es;

				es.onopen = () => {
					if (cancelled || eventSourceRef.current !== es) {
						return;
					}
					attemptRef.current = 0;
					setConnectionStatus("connected");
				};

				es.addEventListener("notification", (event) => {
					if (cancelled) {
						return;
					}
					const payload = parseSSEPayload<Notification>(
						(event as MessageEvent<string>).data,
					);
					if (!payload || typeof payload.id !== "string") {
						return;
					}
					if (!seenNotificationIdsRef.current.has(payload.id)) {
						seenNotificationIdsRef.current.add(payload.id);
						if (!payload.readAt) {
							setUnreadCountState((prev) => prev + 1);
						}
					}
					void queryClient.invalidateQueries({ queryKey: ["notifications"] });
				});

				es.addEventListener("ai_job_completed", (event) => {
					if (cancelled) {
						return;
					}
					const payload = parseSSEPayload<AIJobCompletedEvent>(
						(event as MessageEvent<string>).data,
					);
					if (!payload || typeof payload.jobId !== "string") {
						return;
					}
					for (const listener of listenersRef.current) {
						listener(payload);
					}
					if (payload.poemId) {
						void queryClient.invalidateQueries({
							queryKey: ["poem", payload.poemId],
						});
					}
					void queryClient.invalidateQueries({ queryKey: ["ai-jobs"] });
				});

				es.onerror = () => {
					if (cancelled || eventSourceRef.current !== es) {
						return;
					}
					es.close();
					eventSourceRef.current = null;
					scheduleReconnect();
				};
			} catch {
				if (!cancelled) {
					scheduleReconnect();
				}
			}
		}

		function handleConnectivityOrVisibility() {
			if (cancelled) {
				return;
			}
			if (isTabHidden() || isBrowserOffline()) {
				cleanupStream();
				setConnectionStatus("disconnected");
				return;
			}
			if (!eventSourceRef.current && reconnectTimerRef.current === null) {
				attemptRef.current = 0;
				void connectStream();
			}
		}

		void fetchInitialUnreadCount();
		void connectStream();

		if (typeof document !== "undefined") {
			document.addEventListener(
				"visibilitychange",
				handleConnectivityOrVisibility,
			);
		}
		if (typeof window !== "undefined") {
			window.addEventListener("online", handleConnectivityOrVisibility);
			window.addEventListener("offline", handleConnectivityOrVisibility);
		}

		return () => {
			cancelled = true;
			cleanupStream();
			setConnectionStatus("disconnected");
			if (typeof document !== "undefined") {
				document.removeEventListener(
					"visibilitychange",
					handleConnectivityOrVisibility,
				);
			}
			if (typeof window !== "undefined") {
				window.removeEventListener("online", handleConnectivityOrVisibility);
				window.removeEventListener("offline", handleConnectivityOrVisibility);
			}
		};
	}, [userId, disableSSE, apiClient, queryClient, resolvedBaseOrigin]);

	const value = useMemo<SSEContextValue>(
		() => ({
			connectionStatus,
			unreadCount,
			setUnreadCount,
			subscribeAIJobCompleted,
		}),
		[connectionStatus, unreadCount, setUnreadCount, subscribeAIJobCompleted],
	);

	return <SSEContext.Provider value={value}>{children}</SSEContext.Provider>;
}

export function useSSE(): SSEContextValue {
	const ctx = useContext(SSEContext);
	if (!ctx) {
		throw new Error("useSSE must be used within SSEProvider");
	}
	return ctx;
}
