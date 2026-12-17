import {
	type AIAnalysis,
	type AIJob,
	type AIQuotaSummary,
	type Language,
	type Poem,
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

	removeEventListener(): void {}
	dispatchEvent(): boolean {
		return true;
	}
	close(): void {}

	emitOpen(): void {
		this.onopen?.(new Event("open"));
	}

	emitCustom(type: string, data: unknown): void {
		const event = new MessageEvent(type, { data: JSON.stringify(data) });
		for (const listener of this.listeners.get(type) ?? []) {
			listener(event);
		}
	}
}

const SAMPLE_LANGUAGES: Language[] = [
	{ code: "en", name: "English", nativeName: "English", direction: "ltr" },
	{ code: "ur", name: "Urdu", nativeName: "اردو", direction: "rtl" },
];

const SAMPLE_ANALYSIS: AIAnalysis = {
	form: "Ghazal",
	style: "Classical lyric",
	themes: ["longing", "moonlight"],
	rhymeScheme: "AA BA",
	meter: "Consistent couplet cadence",
	stanzaPattern: "2 couplets",
	insights: "Recurring night imagery anchors the speaker's solitude.",
	isStale: false,
	analyzedAt: "2026-12-17T10:00:00Z",
};

const SAMPLE_QUOTA: AIQuotaSummary = {
	analysis: {
		limit: 10,
		used: 2,
		remaining: 8,
		resetsAt: "2026-12-18T00:00:00Z",
	},
	generate: {
		limit: 5,
		used: 1,
		remaining: 4,
		resetsAt: "2026-12-18T00:00:00Z",
	},
};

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

function makePoem(overrides: Partial<Poem> = {}): Poem {
	return {
		id: "0194f2a8-1111-7d3e-8f4a-5b6c7d8e9f01",
		author: {
			id: "0194f2a8-1b2c-7d3e-8f4a-5b6c7d8e9f01",
			username: "mir_taqi",
			displayName: "Mir Taqi",
			avatarUrl: null,
			primaryLanguage: "en",
			isFollowing: false,
		},
		title: "Evening Courtyard",
		content: "Lanterns flicker on wet stone\nShadows listen all alone",
		language: "en",
		secondaryLanguages: [],
		hashtags: ["evening"],
		status: "published",
		prosodyResult: {
			language: "en",
			lineCount: 2,
			stanzaCount: 1,
			rhymeScheme: "AA",
			meter: { system: "syllable_rhyme" },
		},
		likesCount: 2,
		commentsCount: 0,
		repostsCount: 0,
		isLiked: false,
		isReposted: false,
		publishedAt: "2026-12-16T00:00:00Z",
		createdAt: "2026-12-16T00:00:00Z",
		updatedAt: "2026-12-16T00:00:00Z",
		...overrides,
	};
}

function jsonResponse(body: unknown, status = 200): Response {
	return new Response(JSON.stringify(body), {
		status,
		headers: { "Content-Type": "application/json" },
	});
}

function renderPoemReader(
	fetchImpl: typeof fetch,
	initialSession: Session | null = makeSession(),
	disableSSE = true,
) {
	const queryClient = new QueryClient({
		defaultOptions: { queries: { retry: false } },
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
			<MemoryRouter
				initialEntries={["/p/0194f2a8-1111-7d3e-8f4a-5b6c7d8e9f01"]}
			>
				<AppRoutes />
			</MemoryRouter>
		</AppProviders>,
	);
}

describe("M1-7c AI Analysis Panel on /p/:poemId", () => {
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

	it("gates guests and unverified users cleanly when no analysis exists", async () => {
		const poem = makePoem();
		const fetchSpy = vi.fn<typeof fetch>().mockImplementation(async (input) => {
			const url = input instanceof Request ? input.url : String(input);
			if (url.includes("/api/v1/languages")) {
				return jsonResponse({ data: SAMPLE_LANGUAGES });
			}
			if (url.includes(`/api/v1/poems/${poem.id}`)) {
				return jsonResponse({ data: poem });
			}
			if (url.includes("/api/v1/ai/jobs")) {
				return jsonResponse({
					data: [],
					pagination: { hasMore: false },
					quota: SAMPLE_QUOTA,
				});
			}
			return jsonResponse({ data: [], pagination: { hasMore: false } });
		});

		renderPoemReader(fetchSpy, null);
		const panel = await screen.findByLabelText("AI literary analysis");
		expect(within(panel).getByRole("link", { name: "Sign in" })).toBeTruthy();
		expect(
			within(panel).queryByRole("button", { name: "Analyze with AI" }),
		).toBeNull();

		cleanup();
		renderPoemReader(fetchSpy, makeSession({ emailVerified: false }));
		const unverifiedPanel = await screen.findByLabelText(
			"AI literary analysis",
		);
		expect(
			within(unverifiedPanel).getByText(
				/Verify your email address before requesting AI literary analysis/i,
			),
		).toBeTruthy();
		expect(
			within(unverifiedPanel).queryByRole("button", {
				name: "Analyze with AI",
			}),
		).toBeNull();
	});

	it("displays 200 cached analysis immediately and renders stale warning + Re-analyze", async () => {
		const poem = makePoem({
			aiAnalysis: { ...SAMPLE_ANALYSIS, isStale: true },
		});
		const fetchSpy = vi.fn<typeof fetch>().mockImplementation(async (input) => {
			const req = input instanceof Request ? input : null;
			const url = req ? req.url : String(input);
			const method = req ? req.method : "GET";
			if (url.includes("/api/v1/languages")) {
				return jsonResponse({ data: SAMPLE_LANGUAGES });
			}
			if (
				url.endsWith(`/api/v1/poems/${poem.id}/ai-analysis`) &&
				method === "POST"
			) {
				return jsonResponse({
					data: {
						cached: true,
						analysis: SAMPLE_ANALYSIS,
					},
				});
			}
			if (url.includes(`/api/v1/poems/${poem.id}`) && method === "GET") {
				return jsonResponse({ data: poem });
			}
			if (url.includes("/api/v1/ai/jobs")) {
				return jsonResponse({
					data: [],
					pagination: { hasMore: false },
					quota: SAMPLE_QUOTA,
				});
			}
			return jsonResponse({ data: [], pagination: { hasMore: false } });
		});

		renderPoemReader(fetchSpy, makeSession());
		const panel = await screen.findByLabelText("AI literary analysis");
		expect(
			within(panel).getByText("Outdated — poem edited since analysis"),
		).toBeTruthy();
		expect(
			await within(panel).findByText("Daily quota: 8 of 10 remaining"),
		).toBeTruthy();
		expect(within(panel).queryByText(/authenticity/i)).toBeNull();

		fireEvent.click(within(panel).getByRole("button", { name: "Re-analyze" }));

		await waitFor(() => {
			expect(
				within(panel).queryByText("Outdated — poem edited since analysis"),
			).toBeNull();
		});
		expect(within(panel).getByText("Ghazal")).toBeTruthy();
		expect(within(panel).getByText("longing")).toBeTruthy();
	});

	it("tracks 202 queued analysis via SSE ai_job_completed and updates view", async () => {
		const poem = makePoem();
		const jobId = "0194f2a8-9999-7000-8000-000000000001";
		const completedJob: AIJob = {
			id: jobId,
			jobType: "analysis",
			status: "completed",
			poemId: poem.id,
			analysis: SAMPLE_ANALYSIS,
			createdAt: "2026-12-17T17:00:00Z",
			completedAt: "2026-12-17T17:00:02Z",
		};

		const fetchSpy = vi.fn<typeof fetch>().mockImplementation(async (input) => {
			const req = input instanceof Request ? input : null;
			const url = req ? req.url : String(input);
			const method = req ? req.method : "GET";
			if (url.includes("/api/v1/languages")) {
				return jsonResponse({ data: SAMPLE_LANGUAGES });
			}
			if (url.includes("/api/v1/notifications")) {
				return jsonResponse({
					data: [],
					pagination: { hasMore: false },
					unreadCount: 0,
				});
			}
			if (url.includes("/api/v1/events/ticket") && method === "POST") {
				return jsonResponse(
					{
						data: { ticket: "sse-ticket-ai", expiresIn: 30 },
					},
					201,
				);
			}
			if (
				url.endsWith(`/api/v1/poems/${poem.id}/ai-analysis`) &&
				method === "POST"
			) {
				return jsonResponse(
					{
						data: {
							cached: false,
							job: {
								id: jobId,
								jobType: "analysis",
								status: "queued",
								poemId: poem.id,
								createdAt: "2026-12-17T17:00:00Z",
							},
						},
					},
					202,
				);
			}
			if (url.endsWith(`/api/v1/ai/jobs/${jobId}`) && method === "GET") {
				return jsonResponse({ data: completedJob });
			}
			if (url.includes("/api/v1/ai/jobs")) {
				return jsonResponse({
					data: [],
					pagination: { hasMore: false },
					quota: SAMPLE_QUOTA,
				});
			}
			if (url.includes(`/api/v1/poems/${poem.id}`) && method === "GET") {
				return jsonResponse({ data: poem });
			}
			return jsonResponse({ data: [], pagination: { hasMore: false } });
		});

		renderPoemReader(fetchSpy, makeSession(), false);
		await waitFor(() => {
			expect(MockEventSource.instances).toHaveLength(1);
		});
		act(() => {
			MockEventSource.instances[0]?.emitOpen();
		});

		const panel = await screen.findByLabelText("AI literary analysis");
		fireEvent.click(
			within(panel).getByRole("button", { name: "Analyze with AI" }),
		);

		expect(
			await within(panel).findByLabelText("Generating AI literary analysis"),
		).toBeTruthy();

		act(() => {
			MockEventSource.instances[0]?.emitCustom("ai_job_completed", {
				jobId,
				jobType: "analysis",
				status: "completed",
				poemId: poem.id,
			});
		});

		expect(await within(panel).findByText("Classical lyric")).toBeTruthy();
		expect(within(panel).getByText(SAMPLE_ANALYSIS.insights)).toBeTruthy();
	});

	it("falls back to 3s polling when SSE is disconnected and handles 409, 429, and job failure with Retry", async () => {
		const poem = makePoem();
		const jobId = "0194f2a8-9999-7000-8000-000000000002";
		let postAttempt = 0;
		let pollAttempt = 0;

		const fetchSpy = vi.fn<typeof fetch>().mockImplementation(async (input) => {
			const req = input instanceof Request ? input : null;
			const url = req ? req.url : String(input);
			const method = req ? req.method : "GET";
			if (url.includes("/api/v1/languages")) {
				return jsonResponse({ data: SAMPLE_LANGUAGES });
			}
			if (
				url.endsWith(`/api/v1/poems/${poem.id}/ai-analysis`) &&
				method === "POST"
			) {
				postAttempt += 1;
				if (postAttempt === 1) {
					return jsonResponse(
						{
							error: {
								code: "AI_JOB_IN_PROGRESS",
								message: "Analysis already queued.",
							},
						},
						409,
					);
				}
				if (postAttempt === 2) {
					return jsonResponse(
						{
							error: {
								code: "AI_QUOTA_EXCEEDED",
								message: "Daily AI analysis limit reached.",
							},
						},
						429,
					);
				}
				return jsonResponse(
					{
						data: {
							cached: false,
							job: {
								id: jobId,
								jobType: "analysis",
								status: "queued",
								poemId: poem.id,
								createdAt: "2026-12-17T17:00:00Z",
							},
						},
					},
					202,
				);
			}
			if (url.endsWith(`/api/v1/ai/jobs/${jobId}`) && method === "GET") {
				pollAttempt += 1;
				if (pollAttempt === 1) {
					return jsonResponse({
						data: {
							id: jobId,
							jobType: "analysis",
							status: "failed",
							poemId: poem.id,
							errorMessage: "Provider timed out.",
							createdAt: "2026-12-17T17:00:00Z",
						},
					});
				}
				return jsonResponse({
					data: {
						id: jobId,
						jobType: "analysis",
						status: "completed",
						poemId: poem.id,
						analysis: SAMPLE_ANALYSIS,
						createdAt: "2026-12-17T17:00:00Z",
					},
				});
			}
			if (url.includes("/api/v1/ai/jobs")) {
				return jsonResponse({
					data: [],
					pagination: { hasMore: false },
					quota: SAMPLE_QUOTA,
				});
			}
			if (url.includes(`/api/v1/poems/${poem.id}`) && method === "GET") {
				return jsonResponse({ data: poem });
			}
			return jsonResponse({ data: [], pagination: { hasMore: false } });
		});

		renderPoemReader(fetchSpy, makeSession(), true);
		const panel = await screen.findByLabelText("AI literary analysis");

		// 409 conflict notice
		fireEvent.click(
			within(panel).getByRole("button", { name: "Analyze with AI" }),
		);
		expect(
			await within(panel).findByText("Analysis already queued."),
		).toBeTruthy();

		// 429 quota exceeded error + Retry
		fireEvent.click(
			within(panel).getByRole("button", { name: "Analyze with AI" }),
		);
		expect(
			await within(panel).findByText("Daily AI analysis limit reached."),
		).toBeTruthy();

		// Retry -> 202 queued -> 3s poll returns failed -> Retry -> 3s poll returns completed
		vi.useFakeTimers();
		fireEvent.click(within(panel).getByRole("button", { name: "Retry" }));
		await act(async () => {
			await Promise.resolve();
		});
		expect(
			within(panel).getByLabelText("Generating AI literary analysis"),
		).toBeTruthy();

		await act(async () => {
			await vi.advanceTimersByTimeAsync(3000);
		});
		expect(within(panel).getByText("Provider timed out.")).toBeTruthy();

		fireEvent.click(within(panel).getByRole("button", { name: "Retry" }));
		await act(async () => {
			await Promise.resolve();
		});
		await act(async () => {
			await vi.advanceTimersByTimeAsync(3000);
		});
		vi.useRealTimers();

		expect(await within(panel).findByText("Ghazal")).toBeTruthy();
	});
});
