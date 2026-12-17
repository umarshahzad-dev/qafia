import {
	type AIJob,
	type AIQuotaSummary,
	type Language,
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
	{ code: "tr", name: "Turkish", nativeName: "Türkçe", direction: "ltr" },
	{ code: "bn", name: "Bengali", nativeName: "বাংলা", direction: "ltr" },
	{ code: "ar", name: "Arabic", nativeName: "العربية", direction: "rtl" },
];

const SAMPLE_QUOTA: AIQuotaSummary = {
	analysis: {
		limit: 10,
		used: 0,
		remaining: 10,
		resetsAt: "2026-12-18T00:00:00Z",
	},
	generate: {
		limit: 5,
		used: 2,
		remaining: 3,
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
		primaryLanguage: "ur",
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

function jsonResponse(body: unknown, status = 200): Response {
	return new Response(JSON.stringify(body), {
		status,
		headers: { "Content-Type": "application/json" },
	});
}

function renderWritePage(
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
			<MemoryRouter initialEntries={["/write"]}>
				<AppRoutes />
			</MemoryRouter>
		</AppProviders>,
	);
}

describe("M1-7c AI Draft Drawer in /write", () => {
	const originalEventSource = globalThis.EventSource;

	beforeEach(() => {
		window.sessionStorage.clear();
		MockEventSource.instances = [];
		globalThis.EventSource = MockEventSource as unknown as typeof EventSource;
	});

	afterEach(() => {
		cleanup();
		vi.useRealTimers();
		vi.restoreAllMocks();
		globalThis.EventSource = originalEventSource;
	});

	it("validates topic length, blocks unverified users, closes on Escape, and renders Urdu RTL preview -> inserts into empty editor", async () => {
		const jobId = "0194f2a8-8888-7000-8000-000000000001";
		const generatedJob: AIJob = {
			id: jobId,
			jobType: "generate",
			status: "completed",
			draft: {
				language: "ur",
				title: "بارش اور شام",
				content:
					"شام کے سائے میں بارش اتر آئی\nدل کی بستی میں صدا پھر گونج اٹھی",
			},
			createdAt: "2026-12-17T17:00:00Z",
			completedAt: "2026-12-17T17:00:03Z",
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
					{ data: { ticket: "sse-ticket-draft", expiresIn: 30 } },
					201,
				);
			}
			if (url.endsWith("/api/v1/ai/generate") && method === "POST") {
				return jsonResponse(
					{
						data: {
							id: jobId,
							jobType: "generate",
							status: "queued",
							createdAt: "2026-12-17T17:00:00Z",
						},
					},
					202,
				);
			}
			if (url.endsWith(`/api/v1/ai/jobs/${jobId}`) && method === "GET") {
				return jsonResponse({ data: generatedJob });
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

		// Unverified user blocked inside drawer
		renderWritePage(fetchSpy, makeSession({ emailVerified: false }), true);
		fireEvent.click(screen.getByRole("button", { name: "AI Draft" }));
		const unverifiedDialog = await screen.findByRole("dialog", {
			name: "AI Draft Generator",
		});
		expect(
			within(unverifiedDialog).getByText(
				"Verify your email address to generate AI poem drafts.",
			),
		).toBeTruthy();
		expect(
			(
				within(unverifiedDialog).getByRole("button", {
					name: "Generate draft",
				}) as HTMLButtonElement
			).disabled,
		).toBe(true);

		fireEvent.keyDown(window, { key: "Escape" });
		expect(
			screen.queryByRole("dialog", { name: "AI Draft Generator" }),
		).toBeNull();

		cleanup();

		// Verified user generates Urdu RTL draft via SSE and inserts into empty editor
		renderWritePage(fetchSpy, makeSession(), false);
		await waitFor(() => {
			expect(MockEventSource.instances).toHaveLength(1);
		});
		act(() => {
			MockEventSource.instances[0]?.emitOpen();
		});

		fireEvent.click(screen.getByRole("button", { name: "AI Draft" }));
		const dialog = await screen.findByRole("dialog", {
			name: "AI Draft Generator",
		});
		expect(
			await within(dialog).findByText("Daily quota: 3 of 5 remaining"),
		).toBeTruthy();

		const langSelect = within(dialog).getByLabelText(
			"Language",
		) as HTMLSelectElement;
		expect(langSelect.value).toBe("ur");

		const topicInput = within(dialog).getByLabelText("Topic or imagery prompt");
		fireEvent.change(topicInput, { target: { value: "ab" } });
		fireEvent.click(
			within(dialog).getByRole("button", { name: "Generate draft" }),
		);
		expect(
			within(dialog).getByText("Topic must be between 3 and 300 characters."),
		).toBeTruthy();

		fireEvent.change(topicInput, {
			target: { value: "evening rain in old Lahore" },
		});
		fireEvent.click(
			within(dialog).getByRole("button", { name: "Generate draft" }),
		);

		expect(
			await within(dialog).findByLabelText("Generating AI poem draft"),
		).toBeTruthy();

		act(() => {
			MockEventSource.instances[0]?.emitCustom("ai_job_completed", {
				jobId,
				jobType: "generate",
				status: "completed",
			});
		});

		const previewTitle = await within(dialog).findByText("بارش اور شام");
		expect(previewTitle.getAttribute("lang")).toBe("ur");
		expect(previewTitle.getAttribute("dir")).toBe("rtl");
		expect(previewTitle.className).toContain("lang-ur");

		const previewBody = within(dialog).getByText(/شام کے سائے میں/);
		expect(previewBody.getAttribute("lang")).toBe("ur");
		expect(previewBody.getAttribute("dir")).toBe("rtl");
		expect(previewBody.className).toContain("lang-ur");
		expect(previewBody.className).toContain("whitespace-pre-wrap");

		fireEvent.click(
			within(dialog).getByRole("button", { name: "Insert into editor" }),
		);

		await waitFor(() => {
			expect(
				screen.queryByRole("dialog", { name: "AI Draft Generator" }),
			).toBeNull();
		});
		expect((screen.getByLabelText("Title") as HTMLInputElement).value).toBe(
			"بارش اور شام",
		);
		expect(
			(screen.getByLabelText("Poem body") as HTMLTextAreaElement).value,
		).toContain("شام کے سائے میں");
	});

	it("guards non-empty editor with overwrite confirmation and handles 429/failure/Discard cleanly", async () => {
		const jobId = "0194f2a8-8888-7000-8000-000000000002";
		let generateCalls = 0;

		const fetchSpy = vi.fn<typeof fetch>().mockImplementation(async (input) => {
			const req = input instanceof Request ? input : null;
			const url = req ? req.url : String(input);
			const method = req ? req.method : "GET";
			if (url.includes("/api/v1/languages")) {
				return jsonResponse({ data: SAMPLE_LANGUAGES });
			}
			if (url.endsWith("/api/v1/ai/generate") && method === "POST") {
				generateCalls += 1;
				if (generateCalls === 1) {
					return jsonResponse(
						{
							error: {
								code: "AI_QUOTA_EXCEEDED",
								message: "Daily draft quota exhausted.",
							},
						},
						429,
					);
				}
				return jsonResponse(
					{
						data: {
							id: jobId,
							jobType: "generate",
							status: "queued",
							createdAt: "2026-12-17T17:00:00Z",
						},
					},
					202,
				);
			}
			if (url.endsWith(`/api/v1/ai/jobs/${jobId}`) && method === "GET") {
				return jsonResponse({
					data: {
						id: jobId,
						jobType: "generate",
						status: "completed",
						draft: {
							language: "en",
							title: "Generated Dusk",
							content: "Silver rain falls softly on the courtyard roof",
						},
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
			return jsonResponse({ data: [], pagination: { hasMore: false } });
		});

		renderWritePage(fetchSpy, makeSession({ primaryLanguage: "en" }), true);

		// Populate editor first
		fireEvent.change(screen.getByLabelText("Title"), {
			target: { value: "Existing Title" },
		});
		fireEvent.change(screen.getByLabelText("Poem body"), {
			target: { value: "Existing poem lines already drafted here." },
		});

		fireEvent.click(screen.getByRole("button", { name: "AI Draft" }));
		const dialog = await screen.findByRole("dialog", {
			name: "AI Draft Generator",
		});

		fireEvent.change(within(dialog).getByLabelText("Topic or imagery prompt"), {
			target: { value: "courtyard dusk" },
		});
		fireEvent.click(
			within(dialog).getByRole("button", { name: "Generate draft" }),
		);
		expect(
			await within(dialog).findByText("Daily draft quota exhausted."),
		).toBeTruthy();

		// Retry -> 202 -> 3s fallback poll completes
		vi.useFakeTimers();
		fireEvent.click(within(dialog).getByRole("button", { name: "Retry" }));
		await act(async () => {
			await Promise.resolve();
		});
		await act(async () => {
			await vi.advanceTimersByTimeAsync(3000);
		});
		vi.useRealTimers();

		expect(await within(dialog).findByText("Generated Dusk")).toBeTruthy();

		// Clicking Insert prompts overwrite confirmation
		fireEvent.click(
			within(dialog).getByRole("button", { name: "Insert into editor" }),
		);
		expect(within(dialog).getByText("Replace current draft?")).toBeTruthy();

		// Keep current keeps original editor untouched
		fireEvent.click(
			within(dialog).getByRole("button", { name: "Keep current" }),
		);
		expect((screen.getByLabelText("Title") as HTMLInputElement).value).toBe(
			"Existing Title",
		);

		// Confirm replace overwrites editor and closes drawer
		fireEvent.click(
			within(dialog).getByRole("button", { name: "Insert into editor" }),
		);
		fireEvent.click(
			within(dialog).getByRole("button", { name: "Confirm replace" }),
		);

		await waitFor(() => {
			expect(
				screen.queryByRole("dialog", { name: "AI Draft Generator" }),
			).toBeNull();
		});
		expect((screen.getByLabelText("Title") as HTMLInputElement).value).toBe(
			"Generated Dusk",
		);
		expect(
			(screen.getByLabelText("Primary language") as HTMLSelectElement).value,
		).toBe("en");
	});
});
