import {
	type Language,
	type Notification,
	type NotificationPreferences,
	type PrivateUser,
	type Session,
	createApiClient,
} from "@qafia/api-client";
import { QueryClient } from "@tanstack/react-query";
import {
	act,
	cleanup,
	fireEvent,
	render,
	screen,
	waitFor,
	within,
} from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AppRoutes } from "../../App";
import { AppProviders } from "../../app/providers";

class MockEventSource {
	static instances: MockEventSource[] = [];
	readonly url: string;
	onopen: ((ev: Event) => void) | null = null;
	onerror: ((ev: Event) => void) | null = null;
	closed = false;
	private listeners = new Map<
		string,
		Set<(ev: MessageEvent<string>) => void>
	>();

	constructor(url: string | URL) {
		this.url = String(url);
		MockEventSource.instances.push(this);
	}

	addEventListener(
		type: string,
		listener: EventListenerOrEventListenerObject,
	): void {
		const fn =
			typeof listener === "function"
				? (listener as (ev: MessageEvent<string>) => void)
				: (ev: MessageEvent<string>) => listener.handleEvent(ev);
		let set = this.listeners.get(type);
		if (!set) {
			set = new Set();
			this.listeners.set(type, set);
		}
		set.add(fn);
	}

	removeEventListener(
		type: string,
		listener: EventListenerOrEventListenerObject,
	): void {
		const set = this.listeners.get(type);
		if (!set) {
			return;
		}
		if (typeof listener === "function") {
			set.delete(listener as (ev: MessageEvent<string>) => void);
		}
	}

	dispatchEvent(): boolean {
		return true;
	}

	close(): void {
		this.closed = true;
	}

	emitOpen(): void {
		this.onopen?.(new Event("open"));
	}

	emitError(): void {
		this.onerror?.(new Event("error"));
	}

	emitCustom(type: string, data: unknown): void {
		const event = new MessageEvent(type, {
			data: JSON.stringify(data),
		});
		for (const listener of this.listeners.get(type) ?? []) {
			listener(event);
		}
	}
}

const SAMPLE_LANGUAGES: Language[] = [
	{ code: "en", name: "English", nativeName: "English", direction: "ltr" },
	{ code: "ur", name: "Urdu", nativeName: "اردو", direction: "rtl" },
];

function makeUser(overrides: Partial<PrivateUser> = {}): PrivateUser {
	return {
		id: "0194f2a8-1b2c-7d3e-8f4a-5b6c7d8e9f01",
		username: "mir_taqi",
		displayName: "Mir Taqi",
		email: "poet@example.com",
		emailVerified: true,
		role: "user",
		theme: "system",
		interfaceLanguage: "en",
		primaryLanguage: "en",
		selectedLanguages: ["en", "ur"],
		bio: "",
		location: "",
		influences: [],
		avatarUrl: null,
		coverUrl: null,
		followersCount: 1,
		followingCount: 1,
		poemsCount: 2,
		createdAt: "2026-12-15T00:00:00Z",
		...overrides,
	};
}

function makeSession(overrides: Partial<PrivateUser> = {}): Session {
	return {
		accessToken: "jwt-access-1",
		expiresIn: 900,
		user: makeUser(overrides),
	};
}

function makeNotification(overrides: Partial<Notification> = {}): Notification {
	return {
		id: "0194f2a8-0000-7000-8000-000000000001",
		type: "poem_liked",
		targetType: "poem",
		targetId: "0194f2a8-1111-7d3e-8f4a-5b6c7d8e9f01",
		actor: {
			id: "0194f2a8-2222-7d3e-8f4a-5b6c7d8e9f02",
			username: "ayse",
			displayName: "Ayse Yilmaz",
		},
		metadata: {
			poemId: "0194f2a8-1111-7d3e-8f4a-5b6c7d8e9f01",
			poemTitle: "Autumn Rain",
		},
		createdAt: "2026-12-17T17:00:00Z",
		...overrides,
	};
}

function jsonResponse(body: unknown, status = 200): Response {
	return new Response(JSON.stringify(body), {
		status,
		headers: { "Content-Type": "application/json" },
	});
}

function renderWithRouter(
	initialPath: string,
	fetchImpl: typeof fetch,
	initialSession: Session | null = makeSession(),
	disableSSE = false,
) {
	const queryClient = new QueryClient({
		defaultOptions: {
			queries: { retry: false },
		},
	});
	const apiClient = createApiClient("http://localhost:8080/api/v1", {
		fetch: fetchImpl,
	});
	return render(
		<AppProviders
			queryClient={queryClient}
			apiClient={apiClient}
			initialSession={initialSession}
			skipInitialRefresh={initialSession === null}
			disableSSE={disableSSE}
			apiBaseUrl="http://localhost:8080/api/v1"
		>
			<MemoryRouter initialEntries={[initialPath]}>
				<AppRoutes />
			</MemoryRouter>
		</AppProviders>,
	);
}

describe("M1-7c Notifications, Live SSE & Settings Tab", () => {
	const originalEventSource = globalThis.EventSource;

	beforeEach(() => {
		MockEventSource.instances = [];
		globalThis.EventSource = MockEventSource as unknown as typeof EventSource;
	});

	afterEach(() => {
		cleanup();
		vi.useRealTimers();
		vi.restoreAllMocks();
		globalThis.EventSource = originalEventSource;
	});

	it("connects SSE with single-use ticket when authenticated, increments unread badge live, caps at 99+, reconnects with fresh ticket, and closes on logout", async () => {
		let ticketCounter = 0;
		const fetchSpy = vi.fn<typeof fetch>().mockImplementation(async (input) => {
			const req = input instanceof Request ? input : null;
			const url = req ? req.url : String(input);
			const method = req ? req.method : "GET";

			if (url.includes("/api/v1/languages")) {
				return jsonResponse({ data: SAMPLE_LANGUAGES });
			}
			if (url.includes("/api/v1/notifications") && method === "GET") {
				return jsonResponse({
					data: [],
					pagination: { hasMore: false },
					unreadCount: 99,
				});
			}
			if (url.includes("/api/v1/events/ticket") && method === "POST") {
				ticketCounter += 1;
				return jsonResponse(
					{ data: { ticket: `ticket-${ticketCounter}`, expiresIn: 30 } },
					201,
				);
			}
			if (url.includes("/api/v1/auth/logout")) {
				return jsonResponse({ data: { message: "logged out" } });
			}
			return jsonResponse({ data: [], pagination: { hasMore: false } });
		});

		renderWithRouter("/", fetchSpy, makeSession());

		await waitFor(() => {
			expect(MockEventSource.instances).toHaveLength(1);
		});
		expect(MockEventSource.instances[0]?.url).toBe(
			"http://localhost:8080/api/v1/events/stream?ticket=ticket-1",
		);

		const primaryNav = screen.getByRole("navigation", {
			name: "Primary navigation",
		});
		await waitFor(() => {
			expect(within(primaryNav).getByText("99")).toBeTruthy();
		});

		act(() => {
			MockEventSource.instances[0]?.emitOpen();
			MockEventSource.instances[0]?.emitCustom(
				"notification",
				makeNotification({ id: "0194f2a8-0000-7000-8000-000000000099" }),
			);
		});

		await waitFor(() => {
			expect(within(primaryNav).getAllByText("99+").length).toBeGreaterThan(0);
		});

		vi.useFakeTimers();
		act(() => {
			MockEventSource.instances[0]?.emitError();
		});
		expect(MockEventSource.instances[0]?.closed).toBe(true);

		await act(async () => {
			await vi.advanceTimersByTimeAsync(1000);
		});
		vi.useRealTimers();

		await waitFor(() => {
			expect(MockEventSource.instances).toHaveLength(2);
		});
		expect(MockEventSource.instances[1]?.url).toBe(
			"http://localhost:8080/api/v1/events/stream?ticket=ticket-2",
		);

		const signOutButtons = screen.getAllByRole("button", { name: "Sign out" });
		const firstSignOut = signOutButtons[0];
		expect(firstSignOut).toBeDefined();
		if (firstSignOut) {
			fireEvent.click(firstSignOut);
		}

		await waitFor(() => {
			expect(MockEventSource.instances[1]?.closed).toBe(true);
		});
	});

	it("protects /notifications for guests and renders loading, error+retry, empty+CTA, and populated 7-type feed with mark-read & mark-all-read", async () => {
		const guestFetch = vi
			.fn<typeof fetch>()
			.mockResolvedValue(
				jsonResponse({ data: [], pagination: { hasMore: false } }),
			);
		renderWithRouter("/notifications", guestFetch, null, true);
		expect(
			await screen.findByRole("heading", { name: "Sign in to Qafia" }),
		).toBeTruthy();

		cleanup();

		let listCall = 0;
		const itemsPage1: Notification[] = [
			makeNotification({
				id: "n-1",
				type: "poem_liked",
				targetId: "poem-1",
				metadata: { poemId: "poem-1", poemTitle: "Ghazal One" },
			}),
			makeNotification({
				id: "n-2",
				type: "comment_created",
				targetId: "comment-1",
				metadata: { poemId: "poem-1", poemTitle: "Ghazal One" },
				readAt: "2026-12-17T17:05:00Z",
			}),
			makeNotification({
				id: "n-3",
				type: "comment_replied",
				targetId: "comment-2",
				metadata: { poemId: "poem-2" },
			}),
			makeNotification({
				id: "n-4",
				type: "comment_liked",
				targetId: "comment-3",
				metadata: { poemId: "poem-3" },
			}),
			makeNotification({
				id: "n-5",
				type: "poem_reposted",
				targetId: "poem-4",
			}),
			makeNotification({
				id: "n-6",
				type: "user_followed",
				targetType: "user",
				targetId: "user-9",
				actor: {
					id: "user-9",
					username: "faiz_a",
					displayName: "Faiz Ahmad",
				},
			}),
			makeNotification({
				id: "n-7",
				type: "ai_job_completed",
				targetType: "ai_job",
				targetId: "job-1",
				actor: undefined,
				metadata: { jobType: "analysis", poemId: "poem-7", poemTitle: "Dawn" },
			}),
		];
		const itemsPage2: Notification[] = [
			makeNotification({
				id: "n-8",
				type: "ai_job_completed",
				targetType: "ai_job",
				targetId: "job-2",
				actor: undefined,
				metadata: { jobType: "generate" },
			}),
		];

		const emptyFetch = vi
			.fn<typeof fetch>()
			.mockImplementation(async (input) => {
				const url = input instanceof Request ? input.url : String(input);
				if (url.includes("/api/v1/languages")) {
					return jsonResponse({ data: SAMPLE_LANGUAGES });
				}
				if (url.includes("/api/v1/notifications")) {
					listCall += 1;
					if (listCall === 1) {
						return jsonResponse(
							{ error: { code: "SERVER_ERROR", message: "Feed unavailable." } },
							500,
						);
					}
					return jsonResponse({
						data: [],
						pagination: { hasMore: false },
						unreadCount: 0,
					});
				}
				return jsonResponse({ data: [], pagination: { hasMore: false } });
			});

		renderWithRouter("/notifications", emptyFetch, makeSession(), true);
		expect(
			screen.getByLabelText("Loading notifications").getAttribute("aria-busy"),
		).toBe("true");

		const main = screen.getByRole("main");
		const alert = await within(main).findByRole("alert");
		expect(alert.textContent).toContain("Feed unavailable.");
		fireEvent.click(within(alert).getByRole("button", { name: "Retry" }));

		expect(await within(main).findByText("No notifications yet.")).toBeTruthy();
		expect(
			within(main)
				.getByRole("link", { name: "Explore poems" })
				.getAttribute("href"),
		).toBe("/explore");

		cleanup();

		const populatedFetch = vi
			.fn<typeof fetch>()
			.mockImplementation(async (input) => {
				const req = input instanceof Request ? input : null;
				const url = req ? req.url : String(input);
				const method = req ? req.method : "GET";

				if (url.includes("/api/v1/languages")) {
					return jsonResponse({ data: SAMPLE_LANGUAGES });
				}
				if (
					url.includes("/api/v1/notifications/n-1/read") &&
					method === "POST"
				) {
					return jsonResponse({
						data: {
							notification: {
								...itemsPage1[0],
								readAt: "2026-12-17T18:00:00Z",
							},
							unreadCount: 6,
						},
					});
				}
				if (
					url.includes("/api/v1/notifications/read-all") &&
					method === "POST"
				) {
					return jsonResponse({
						data: { markedCount: 6, unreadCount: 0 },
					});
				}
				if (url.includes("/api/v1/notifications") && method === "GET") {
					const parsed = new URL(url);
					const cursor = parsed.searchParams.get("cursor");
					if (cursor === "page-2") {
						return jsonResponse({
							data: itemsPage2,
							pagination: { hasMore: false },
							unreadCount: 7,
						});
					}
					return jsonResponse({
						data: itemsPage1,
						pagination: { hasMore: true, nextCursor: "page-2" },
						unreadCount: 7,
					});
				}
				return jsonResponse({ data: [], pagination: { hasMore: false } });
			});

		renderWithRouter("/notifications", populatedFetch, makeSession(), true);

		const populatedMain = screen.getByRole("main");
		expect(
			await within(populatedMain).findByText("liked your poem"),
		).toBeTruthy();
		expect(
			within(populatedMain).getByText("commented on your poem"),
		).toBeTruthy();
		expect(
			within(populatedMain).getByText("replied to your comment"),
		).toBeTruthy();
		expect(within(populatedMain).getByText("liked your comment")).toBeTruthy();
		expect(within(populatedMain).getByText("reposted your poem")).toBeTruthy();
		expect(
			within(populatedMain).getByText("started following you"),
		).toBeTruthy();
		expect(
			within(populatedMain).getByText(
				"completed literary analysis for your poem",
			),
		).toBeTruthy();
		expect(within(populatedMain).getByText("Qafia AI")).toBeTruthy();

		const openLinks = within(populatedMain).getAllByRole("link", {
			name: "Open",
		});
		const hrefs = openLinks.map((link) => link.getAttribute("href"));
		expect(hrefs).toContain("/p/poem-1");
		expect(hrefs).toContain("/p/poem-1#comments");
		expect(hrefs).toContain("/p/poem-2#comments");
		expect(hrefs).toContain("/p/poem-3#comments");
		expect(hrefs).toContain("/p/poem-4");
		expect(hrefs).toContain("/p/poem-7");
		expect(
			within(populatedMain)
				.getByRole("link", { name: "View profile" })
				.getAttribute("href"),
		).toBe("/u/faiz_a");

		fireEvent.click(
			within(populatedMain).getByRole("button", { name: "Load more" }),
		);
		expect(
			await within(populatedMain).findByText("completed your AI poem draft"),
		).toBeTruthy();
		expect(
			within(populatedMain)
				.getByRole("link", { name: "Open editor" })
				.getAttribute("href"),
		).toBe("/write");

		const primaryNav = screen.getByRole("navigation", {
			name: "Primary navigation",
		});
		await waitFor(() => {
			expect(within(primaryNav).getByText("7")).toBeTruthy();
		});

		const markReadButtons = within(populatedMain).getAllByRole("button", {
			name: "Mark read",
		});
		const firstMarkRead = markReadButtons[0];
		expect(firstMarkRead).toBeDefined();
		if (firstMarkRead) {
			fireEvent.click(firstMarkRead);
		}
		await waitFor(() => {
			expect(within(primaryNav).getByText("6")).toBeTruthy();
		});

		fireEvent.click(
			within(populatedMain).getByRole("button", { name: "Mark all read" }),
		);
		await waitFor(() => {
			expect(within(primaryNav).queryByText("6")).toBeNull();
		});
	});

	it("renders /settings?tab=notifications with 7 role=switch toggles, handles error+retry, and persists PATCH updates", async () => {
		let prefs: NotificationPreferences = {
			poemLiked: true,
			commentCreated: true,
			commentReplied: true,
			commentLiked: false,
			poemReposted: true,
			userFollowed: true,
			aiJobCompleted: true,
		};
		let getCalls = 0;

		const fetchSpy = vi.fn<typeof fetch>().mockImplementation(async (input) => {
			const req = input instanceof Request ? input : null;
			const url = req ? req.url : String(input);
			const method = req ? req.method : "GET";

			if (url.includes("/api/v1/languages")) {
				return jsonResponse({ data: SAMPLE_LANGUAGES });
			}
			if (url.includes("/api/v1/notifications/preferences")) {
				if (method === "GET") {
					getCalls += 1;
					if (getCalls === 1) {
						return jsonResponse(
							{
								error: { code: "SERVER_ERROR", message: "Prefs load failed." },
							},
							500,
						);
					}
					return jsonResponse({ data: prefs });
				}
				if (method === "PATCH") {
					const body = req
						? ((await req.json()) as Partial<NotificationPreferences>)
						: {};
					prefs = { ...prefs, ...body };
					return jsonResponse({ data: prefs });
				}
			}
			return jsonResponse({ data: [], pagination: { hasMore: false } });
		});

		renderWithRouter(
			"/settings?tab=notifications",
			fetchSpy,
			makeSession(),
			true,
		);

		const main = screen.getByRole("main");
		expect(
			within(main)
				.getByLabelText("Loading notification preferences")
				.getAttribute("aria-busy"),
		).toBe("true");

		const alert = await within(main).findByRole("alert");
		expect(alert.textContent).toContain("Prefs load failed.");
		fireEvent.click(within(alert).getByRole("button", { name: "Retry" }));

		const switches = await within(main).findAllByRole("switch");
		expect(switches).toHaveLength(7);
		for (const sw of switches) {
			expect(sw.className).toContain("min-h-11");
		}

		const commentLikedSwitch = within(main).getByRole("switch", {
			name: "Comment likes",
		});
		expect(commentLikedSwitch.getAttribute("aria-checked")).toBe("false");
		fireEvent.click(commentLikedSwitch);

		await waitFor(() => {
			expect(
				within(main)
					.getByRole("switch", { name: "Comment likes" })
					.getAttribute("aria-checked"),
			).toBe("true");
		});
		expect(
			await within(main).findByText("Comment likes notifications enabled."),
		).toBeTruthy();
	});
});
