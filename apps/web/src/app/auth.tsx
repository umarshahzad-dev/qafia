import {
	type ApiClient,
	type ApiMiddleware,
	type PrivateUser,
	type Session,
	extractApiErrorDetail,
} from "@qafia/api-client";
import { useQueryClient } from "@tanstack/react-query";
import {
	type ReactNode,
	createContext,
	useCallback,
	useContext,
	useEffect,
	useId,
	useLayoutEffect,
	useMemo,
	useRef,
	useState,
} from "react";
import { Link, Navigate, useLocation } from "react-router";
import { purgeAllDraftBackups } from "../features/editor/draftStorage";
import { type ThemePreference, useApiClient, useTheme } from "./providers";

export const CSRF_HEADER_NAME = "X-Requested-With";
export const CSRF_HEADER_VALUE = "QafiaWeb";

export type AuthStatus = "loading" | "authenticated" | "unauthenticated";

export interface AuthContextValue {
	status: AuthStatus;
	user: PrivateUser | null;
	accessToken: string | null;
	accountDeleted: boolean;
	setSession: (session: Session) => void;
	updateUser: (nextUser: PrivateUser) => void;
	clearSession: () => void;
	clearLocalSession: () => void;
	refreshSession: () => Promise<Session | null>;
	refreshUser: () => Promise<PrivateUser | null>;
	logout: () => Promise<void>;
}

const AuthContext = createContext<AuthContextValue | null>(null);

const PUBLIC_AUTH_PATHS = new Set([
	"/api/v1/auth/login",
	"/api/v1/auth/register",
	"/api/v1/auth/refresh",
	"/api/v1/auth/logout",
	"/api/v1/auth/google",
	"/api/v1/auth/verify-email",
	"/api/v1/auth/forgot-password",
	"/api/v1/auth/reset-password",
]);

const inFlightRefreshes = new WeakMap<ApiClient, Promise<Session | null>>();

function isThemePreference(value: string): value is ThemePreference {
	return value === "light" || value === "dark" || value === "system";
}

function getRequestPathname(rawUrl: string): string {
	try {
		const base =
			typeof window !== "undefined"
				? window.location.origin
				: "http://localhost";
		return new URL(rawUrl, base).pathname.replace(/\/+$/, "");
	} catch {
		return rawUrl;
	}
}

function isPublicAuthPath(rawUrl: string): boolean {
	return PUBLIC_AUTH_PATHS.has(getRequestPathname(rawUrl));
}

export interface AuthProviderProps {
	children: ReactNode;
	initialSession?: Session | null;
	skipInitialRefresh?: boolean;
}

export function AuthProvider({
	children,
	initialSession,
	skipInitialRefresh = false,
}: AuthProviderProps) {
	const apiClient = useApiClient();
	const queryClient = useQueryClient();
	const { setTheme } = useTheme();

	const hasInitialSession = initialSession !== undefined;
	const [status, setStatus] = useState<AuthStatus>(() => {
		if (hasInitialSession) {
			return initialSession ? "authenticated" : "unauthenticated";
		}
		return skipInitialRefresh ? "unauthenticated" : "loading";
	});
	const [user, setUser] = useState<PrivateUser | null>(
		() => initialSession?.user ?? null,
	);
	const [accessToken, setAccessToken] = useState<string | null>(
		() => initialSession?.accessToken ?? null,
	);
	const [accountDeleted, setAccountDeleted] = useState(false);

	const accessTokenRef = useRef<string | null>(
		initialSession?.accessToken ?? null,
	);
	const lastUserIdRef = useRef<string | null>(initialSession?.user.id ?? null);
	const mountedRef = useRef(true);

	useEffect(() => {
		mountedRef.current = true;
		return () => {
			mountedRef.current = false;
		};
	}, []);

	const clearPrivateQueryCache = useCallback(() => {
		queryClient.removeQueries({
			predicate: (query) => query.queryKey[0] !== "languages",
		});
	}, [queryClient]);

	const applySession = useCallback(
		(session: Session) => {
			const prevUserId = lastUserIdRef.current;
			accessTokenRef.current = session.accessToken;
			lastUserIdRef.current = session.user.id;
			if (prevUserId !== session.user.id) {
				if (prevUserId !== null) {
					purgeAllDraftBackups(prevUserId);
				}
				clearPrivateQueryCache();
			}
			if (mountedRef.current) {
				setAccountDeleted(false);
				setAccessToken(session.accessToken);
				setUser(session.user);
				setStatus("authenticated");
				if (isThemePreference(session.user.theme)) {
					setTheme(session.user.theme);
				}
			}
		},
		[clearPrivateQueryCache, setTheme],
	);

	const clearSession = useCallback(() => {
		const hadUser = lastUserIdRef.current !== null;
		accessTokenRef.current = null;
		lastUserIdRef.current = null;
		if (hadUser) {
			clearPrivateQueryCache();
		}
		if (mountedRef.current) {
			setAccessToken(null);
			setUser(null);
			setStatus("unauthenticated");
		}
	}, [clearPrivateQueryCache]);

	const updateUser = useCallback(
		(nextUser: PrivateUser) => {
			lastUserIdRef.current = nextUser.id;
			if (mountedRef.current) {
				setUser(nextUser);
				setStatus("authenticated");
				if (isThemePreference(nextUser.theme)) {
					setTheme(nextUser.theme);
				}
			}
		},
		[setTheme],
	);

	const clearLocalSession = useCallback(() => {
		if (mountedRef.current) {
			setAccountDeleted(true);
		}
		purgeAllDraftBackups();
		clearSession();
		queryClient.clear();
	}, [clearSession, queryClient]);

	const refreshSession = useCallback((): Promise<Session | null> => {
		const existing = inFlightRefreshes.get(apiClient);
		if (existing) {
			return existing;
		}

		if (typeof apiClient.POST !== "function") {
			clearSession();
			return Promise.resolve(null);
		}

		const promise = (async (): Promise<Session | null> => {
			try {
				const result = await apiClient.POST("/api/v1/auth/refresh", {
					headers: {
						[CSRF_HEADER_NAME]: CSRF_HEADER_VALUE,
					},
					credentials: "include",
				});
				if (result.data?.data) {
					applySession(result.data.data);
					return result.data.data;
				}
				clearSession();
				return null;
			} catch {
				clearSession();
				return null;
			} finally {
				inFlightRefreshes.delete(apiClient);
			}
		})();

		inFlightRefreshes.set(apiClient, promise);
		return promise;
	}, [apiClient, applySession, clearSession]);

	const refreshUser = useCallback(async (): Promise<PrivateUser | null> => {
		if (typeof apiClient.GET !== "function") {
			return null;
		}
		try {
			const result = await apiClient.GET("/api/v1/auth/me");
			if (result.data?.data) {
				const nextUser = result.data.data;
				if (mountedRef.current) {
					setUser(nextUser);
					setStatus("authenticated");
					if (isThemePreference(nextUser.theme)) {
						setTheme(nextUser.theme);
					}
				}
				return nextUser;
			}
		} catch {
			// Preserve existing state on transient read failure.
		}
		return null;
	}, [apiClient, setTheme]);

	const logout = useCallback(async () => {
		try {
			if (typeof apiClient.POST === "function") {
				await apiClient.POST("/api/v1/auth/logout", {
					headers: {
						[CSRF_HEADER_NAME]: CSRF_HEADER_VALUE,
					},
					credentials: "include",
				});
			}
		} catch {
			// Always clear local session even if network logout fails.
		} finally {
			purgeAllDraftBackups();
			clearSession();
			queryClient.clear();
		}
	}, [apiClient, clearSession, queryClient]);

	const refreshSessionRef = useRef(refreshSession);
	refreshSessionRef.current = refreshSession;
	const clearSessionRef = useRef(clearSession);
	clearSessionRef.current = clearSession;

	useLayoutEffect(() => {
		if (
			typeof apiClient.use !== "function" ||
			typeof apiClient.eject !== "function"
		) {
			return;
		}

		const retriedRequests = new WeakSet<Request>();
		const backupRequests = new WeakMap<Request, Request>();

		const middleware: ApiMiddleware = {
			onRequest({ request }) {
				const token = accessTokenRef.current;
				const headers = new Headers(request.headers);
				if (token && !headers.has("Authorization")) {
					headers.set("Authorization", `Bearer ${token}`);
				}
				const nextRequest = new Request(request, {
					headers,
					credentials: "include",
				});
				if (retriedRequests.has(request)) {
					retriedRequests.add(nextRequest);
				} else if (!isPublicAuthPath(nextRequest.url)) {
					backupRequests.set(nextRequest, nextRequest.clone());
				}
				return nextRequest;
			},
			async onResponse({ request, response, options }) {
				const backup = backupRequests.get(request);
				backupRequests.delete(request);

				if (
					response.status !== 401 ||
					retriedRequests.has(request) ||
					isPublicAuthPath(request.url)
				) {
					return response;
				}

				const payload = await response
					.clone()
					.json()
					.catch(() => null);
				if (extractApiErrorDetail(payload).code !== "UNAUTHENTICATED") {
					return response;
				}

				const refreshed = await refreshSessionRef.current();
				if (!refreshed) {
					clearSessionRef.current();
					return response;
				}

				const source = backup ?? request;
				const headers = new Headers(source.headers);
				headers.set("Authorization", `Bearer ${refreshed.accessToken}`);
				const retryRequest = new Request(source, {
					headers,
					credentials: "include",
				});
				retriedRequests.add(retryRequest);

				const fetchFn = options.fetch ?? globalThis.fetch;
				return fetchFn(retryRequest);
			},
		};

		apiClient.use(middleware);
		return () => {
			apiClient.eject(middleware);
		};
	}, [apiClient]);

	useEffect(() => {
		if (hasInitialSession || skipInitialRefresh) {
			return;
		}
		void refreshSession();
	}, [hasInitialSession, skipInitialRefresh, refreshSession]);

	const value = useMemo<AuthContextValue>(
		() => ({
			status,
			user,
			accessToken,
			accountDeleted,
			setSession: applySession,
			updateUser,
			clearSession,
			clearLocalSession,
			refreshSession,
			refreshUser,
			logout,
		}),
		[
			status,
			user,
			accessToken,
			accountDeleted,
			applySession,
			updateUser,
			clearSession,
			clearLocalSession,
			refreshSession,
			refreshUser,
			logout,
		],
	);

	return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthContextValue {
	const ctx = useContext(AuthContext);
	if (!ctx) {
		throw new Error("useAuth must be used within AuthProvider");
	}
	return ctx;
}

function SessionLoadingSkeleton() {
	return (
		<section
			aria-busy="true"
			aria-label="Checking session"
			className="space-y-4 rounded-xl border border-hairline bg-surface p-6"
		>
			<div className="h-5 w-32 animate-pulse rounded bg-subtle" />
			<div className="h-8 w-56 animate-pulse rounded bg-subtle" />
			<div className="h-24 animate-pulse rounded-xl bg-subtle" />
		</section>
	);
}

export function RequireAuth({ children }: { children: ReactNode }) {
	const { status, accountDeleted } = useAuth();
	const location = useLocation();

	if (status === "loading") {
		return <SessionLoadingSkeleton />;
	}

	if (status !== "authenticated") {
		if (accountDeleted) {
			return <Navigate to="/" replace />;
		}
		const target = `${location.pathname}${location.search}`;
		return (
			<Navigate to={`/login?next=${encodeURIComponent(target)}`} replace />
		);
	}

	return <>{children}</>;
}

export function RequireAdmin({ children }: { children: ReactNode }) {
	const { status, user, accountDeleted } = useAuth();
	const location = useLocation();
	const headingId = useId();

	if (status === "loading") {
		return <SessionLoadingSkeleton />;
	}

	if (status !== "authenticated" || !user) {
		if (accountDeleted) {
			return <Navigate to="/" replace />;
		}
		const target = `${location.pathname}${location.search}`;
		return (
			<Navigate to={`/login?next=${encodeURIComponent(target)}`} replace />
		);
	}

	if (user.role !== "admin") {
		return (
			<section
				aria-labelledby={headingId}
				className="space-y-4 rounded-xl border border-hairline bg-surface p-6 sm:p-8"
			>
				<p className="text-xs font-semibold uppercase tracking-widest text-danger">
					403 Forbidden
				</p>
				<h1
					id={headingId}
					className="font-display text-2xl font-semibold tracking-tight text-ink"
				>
					403 Access Denied
				</h1>
				<p className="text-sm leading-relaxed text-muted">
					Administrator privileges are required to view moderation reports and
					audit logs.
				</p>
				<div>
					<Link
						to="/"
						className="inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90"
					>
						Back to Home
					</Link>
				</div>
			</section>
		);
	}

	return <>{children}</>;
}
