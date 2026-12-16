import {
	type ApiClient,
	type Language,
	type Poem,
	type PrivateUser,
	type ProsodyResult,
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
import { MemoryRouter, useLocation } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AppRoutes } from "../../App";
import { AppProviders } from "../../app/providers";
import { draftStorageKey, writeDraftBackup } from "./draftStorage";

const DEFAULT_USER_ID = "0194f2a8-1b2c-7d3e-8f4a-5b6c7d8e9f01";

const SAMPLE_LANGUAGES: Language[] = [
	{ code: "en", name: "English", nativeName: "English", direction: "ltr" },
	{ code: "ur", name: "Urdu", nativeName: "اردو", direction: "rtl" },
	{ code: "tr", name: "Turkish", nativeName: "Türkçe", direction: "ltr" },
	{ code: "bn", name: "Bengali", nativeName: "বাংলা", direction: "ltr" },
	{ code: "ar", name: "Arabic", nativeName: "العربية", direction: "rtl" },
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
		selectedLanguages: ["en"],
		bio: "",
		location: "",
		influences: [],
		avatarUrl: null,
		coverUrl: null,
		followersCount: 0,
		followingCount: 0,
		poemsCount: 0,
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
		id: "0194f2a8-aaaa-7d3e-8f4a-5b6c7d8e9f11",
		author: {
			id: "0194f2a8-1b2c-7d3e-8f4a-5b6c7d8e9f01",
			username: "mir_taqi",
			displayName: "Mir Taqi",
			avatarUrl: null,
			primaryLanguage: "en",
			isFollowing: false,
		},
		title: "Evening Ghazal",
		content: "دل کی بات لبوں پر ہے\nشام کا رنگ نظر میں ہے",
		language: "ur",
		secondaryLanguages: ["en"],
		hashtags: ["ghazal"],
		status: "draft",
		prosodyResult: {
			language: "ur",
			lineCount: 2,
			stanzaCount: 1,
			rhymeScheme: "AA",
			formHint: "matla",
			radif: "ہے",
			qafiaStems: ["لبوں", "نظر"],
			isMatla: true,
			meter: {
				system: "radif_qafia",
				syllablesPerLine: [8, 8],
			},
		},
		likesCount: 0,
		commentsCount: 0,
		repostsCount: 0,
		isLiked: false,
		isReposted: false,
		publishedAt: null,
		createdAt: "2026-12-16T10:00:00Z",
		updatedAt: "2026-12-16T10:00:00Z",
		...overrides,
	};
}

function jsonResponse(body: unknown, status = 200): Response {
	return new Response(JSON.stringify(body), {
		status,
		headers: { "Content-Type": "application/json" },
	});
}

function errorResponse(
	code: string,
	message: string,
	status: number,
	fields?: Record<string, string[]>,
): Response {
	return jsonResponse(
		{
			error: {
				code,
				message,
				...(fields ? { fields } : {}),
				requestId: "req-editor-1",
			},
		},
		status,
	);
}

function requestUrl(input: RequestInfo | URL): string {
	return input instanceof Request ? input.url : String(input);
}

function requestMethod(input: RequestInfo | URL, init?: RequestInit): string {
	return (
		init?.method ?? (input instanceof Request ? input.method : "GET")
	).toUpperCase();
}

async function readJsonBody(
	input: RequestInfo | URL,
	init?: RequestInit,
): Promise<Record<string, unknown>> {
	if (typeof init?.body === "string") {
		return JSON.parse(init.body) as Record<string, unknown>;
	}
	if (input instanceof Request) {
		const text = await input.clone().text();
		return text ? (JSON.parse(text) as Record<string, unknown>) : {};
	}
	return {};
}

function LocationProbe() {
	const location = useLocation();
	return <output data-testid="location-probe">{location.pathname}</output>;
}

function renderEditor(
	initialPath: string,
	apiClient: ApiClient,
	initialSession: Session | null = makeSession(),
) {
	Object.defineProperty(window, "matchMedia", {
		writable: true,
		configurable: true,
		value: vi.fn().mockImplementation(() => ({
			matches: false,
			media: "",
			onchange: null,
			addEventListener: vi.fn(),
			removeEventListener: vi.fn(),
			addListener: vi.fn(),
			removeListener: vi.fn(),
			dispatchEvent: vi.fn(),
		})),
	});
	const queryClient = new QueryClient({
		defaultOptions: {
			queries: { retry: false },
		},
	});
	return render(
		<AppProviders
			queryClient={queryClient}
			apiClient={apiClient}
			initialSession={initialSession}
			skipInitialRefresh
		>
			<MemoryRouter initialEntries={[initialPath]}>
				<LocationProbe />
				<AppRoutes />
			</MemoryRouter>
		</AppProviders>,
	);
}

describe("RTL Poem Editor (/write & /write/:poemId)", () => {
	beforeEach(() => {
		window.sessionStorage.clear();
		window.localStorage.clear();
	});

	afterEach(() => {
		vi.useRealTimers();
		cleanup();
		vi.restoreAllMocks();
	});

	it("handles language direction defaults, manual RTL/LTR toggle, secondary languages, hashtags, script detection chip, and live prosody", async () => {
		const previewResult: ProsodyResult = {
			language: "ur",
			lineCount: 2,
			stanzaCount: 1,
			rhymeScheme: "AA",
			formHint: "matla",
			radif: "ہے",
			qafiaStems: ["پر", "میں"],
			isMatla: true,
			meter: {
				system: "radif_qafia",
				syllablesPerLine: [8, 8],
			},
		};

		const fetchMock = vi.fn<typeof fetch>((input) => {
			const url = requestUrl(input);
			if (url.endsWith("/api/v1/languages")) {
				return Promise.resolve(jsonResponse({ data: SAMPLE_LANGUAGES }));
			}
			if (url.endsWith("/api/v1/poems/detect-language")) {
				return Promise.resolve(
					jsonResponse({
						data: {
							language: "ur",
							confidence: 0.96,
							script: "Arabic",
							direction: "rtl",
						},
					}),
				);
			}
			if (url.endsWith("/api/v1/poems/preview-prosody")) {
				return Promise.resolve(jsonResponse({ data: previewResult }));
			}
			return Promise.resolve(errorResponse("NOT_FOUND", "Not found", 404));
		});

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});
		renderEditor("/write", client);

		const main = screen.getByRole("main");
		const bodyInput = await within(main).findByLabelText("Poem body");
		const titleInput = within(main).getByLabelText("Title");
		const langSelect = within(main).getByLabelText(
			"Primary language",
		) as HTMLSelectElement;

		expect(langSelect.value).toBe("en");
		expect(bodyInput.getAttribute("dir")).toBe("ltr");
		expect(bodyInput.className).toContain("lang-ltr");

		// Manual direction toggle updates dir without mutating language
		const dirToggle = within(main).getByRole("button", {
			name: /Direction:/i,
		});
		fireEvent.click(dirToggle);
		expect(bodyInput.getAttribute("dir")).toBe("rtl");
		expect(titleInput.getAttribute("dir")).toBe("rtl");
		expect(langSelect.value).toBe("en");

		// Switch back to LTR and enter Urdu verses to trigger debounced detection + prosody
		fireEvent.click(dirToggle);
		expect(bodyInput.getAttribute("dir")).toBe("ltr");

		vi.useFakeTimers();
		fireEvent.change(bodyInput, {
			target: { value: "دل کی بات لبوں پر ہے\nشام کا رنگ نظر میں ہے" },
		});

		await act(async () => {
			await vi.advanceTimersByTimeAsync(650);
		});
		vi.useRealTimers();

		const switchBtn = await within(main).findByRole("button", {
			name: "Switch to Urdu",
		});
		fireEvent.click(switchBtn);

		expect(langSelect.value).toBe("ur");
		expect(bodyInput.getAttribute("dir")).toBe("rtl");
		expect(bodyInput.className).toContain("lang-ur");

		// Live prosody panel renders radif/qafia/matla
		expect(await within(main).findByText("Matla")).toBeTruthy();
		expect(within(main).getByText("Radif")).toBeTruthy();
		expect(within(main).getByText("Qafia stems")).toBeTruthy();

		// Secondary languages capped at 2
		const turkishBtn = within(main).getByRole("button", { name: /Turkish/i });
		const englishBtn = within(main).getByRole("button", { name: /English/i });
		const bengaliBtn = within(main).getByRole("button", { name: /Bengali/i });
		fireEvent.click(turkishBtn);
		fireEvent.click(englishBtn);
		expect((bengaliBtn as HTMLButtonElement).disabled).toBe(true);

		// Hashtags strip #, dedupe, and enforce max 5
		const tagInput = within(main).getByLabelText(/Hashtags/i);
		fireEvent.change(tagInput, {
			target: { value: "#Ghazal, ghazal, shayari" },
		});
		fireEvent.keyDown(tagInput, { key: "Enter" });
		expect(within(main).getByText("#ghazal")).toBeTruthy();
		expect(within(main).getByText("#shayari")).toBeTruthy();
		expect(within(main).getAllByText("#ghazal")).toHaveLength(1);
	});

	it("backs up edits to sessionStorage, warns on beforeunload, and shows Restore/Discard banner on reload", async () => {
		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: vi.fn<typeof fetch>((input) => {
				if (requestUrl(input).endsWith("/api/v1/languages")) {
					return Promise.resolve(jsonResponse({ data: SAMPLE_LANGUAGES }));
				}
				return Promise.resolve(jsonResponse({ data: null }));
			}),
		});

		const firstRender = renderEditor("/write", client);
		const titleInput = await screen.findByLabelText("Title");
		const bodyInput = screen.getByLabelText("Poem body");

		fireEvent.change(titleInput, { target: { value: "Midnight Verse" } });
		fireEvent.change(bodyInput, {
			target: {
				value: "Raindrops gather on the sill\nAll the streets are still",
			},
		});

		await waitFor(() => {
			expect(
				window.sessionStorage.getItem(
					draftStorageKey(DEFAULT_USER_ID, undefined),
				),
			).toContain("Midnight Verse");
		});

		// beforeunload triggers preventDefault while dirty
		const unloadEvent = new Event("beforeunload", { cancelable: true });
		window.dispatchEvent(unloadEvent);
		expect(unloadEvent.defaultPrevented).toBe(true);

		// Unmount and remount to simulate page reload with existing backup
		firstRender.unmount();
		renderEditor("/write", client);

		expect(
			await screen.findByText("Unsaved draft found in this session"),
		).toBeTruthy();
		fireEvent.click(screen.getByRole("button", { name: "Restore draft" }));
		expect((screen.getByLabelText("Title") as HTMLInputElement).value).toBe(
			"Midnight Verse",
		);

		// Remount and test Discard backup
		cleanup();
		renderEditor("/write", client);
		fireEvent.click(
			await screen.findByRole("button", { name: "Discard backup" }),
		);
		expect(
			window.sessionStorage.getItem(
				draftStorageKey(DEFAULT_USER_ID, undefined),
			),
		).toBeNull();
	});

	it("guards publishing for unverified users, maps 422 field errors, and handles meta.addedLanguage on publish", async () => {
		const unverifiedClient = createApiClient("http://localhost:8080/api/v1", {
			fetch: vi.fn<typeof fetch>((input) => {
				if (requestUrl(input).endsWith("/api/v1/languages")) {
					return Promise.resolve(jsonResponse({ data: SAMPLE_LANGUAGES }));
				}
				return Promise.resolve(errorResponse("NOT_FOUND", "Not found", 404));
			}),
		});

		renderEditor(
			"/write",
			unverifiedClient,
			makeSession({ emailVerified: false }),
		);
		expect(
			await screen.findByText(/Verify your email address to publish poems/i),
		).toBeTruthy();
		expect(
			(
				screen.getByRole("button", {
					name: "Publish poem",
				}) as HTMLButtonElement
			).disabled,
		).toBe(true);
		cleanup();

		// Verified user: 422 field errors then successful publish with meta.addedLanguage
		let postAttempt = 0;
		const publishedPoem = makePoem({
			id: "0194f2a8-bbbb-7d3e-8f4a-5b6c7d8e9f22",
			status: "published",
			language: "ur",
			publishedAt: "2026-12-16T12:00:00Z",
		});

		const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
			const url = requestUrl(input);
			const method = requestMethod(input, init);
			if (url.endsWith("/api/v1/languages")) {
				return jsonResponse({ data: SAMPLE_LANGUAGES });
			}
			if (url.endsWith("/api/v1/poems") && method === "POST") {
				postAttempt += 1;
				if (postAttempt === 1) {
					return errorResponse(
						"VALIDATION_ERROR",
						"One or more fields are invalid.",
						422,
						{ title: ["Title rejected by server."] },
					);
				}
				return jsonResponse(
					{
						data: publishedPoem,
						meta: { addedLanguage: "ur" },
					},
					201,
				);
			}
			if (url.endsWith("/api/v1/auth/me")) {
				return jsonResponse({
					data: makeUser({ selectedLanguages: ["en", "ur"] }),
				});
			}
			if (url.endsWith(`/api/v1/poems/${publishedPoem.id}`)) {
				return jsonResponse({ data: publishedPoem });
			}
			return errorResponse("NOT_FOUND", "Not found", 404);
		});

		const verifiedClient = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});
		renderEditor(
			"/write",
			verifiedClient,
			makeSession({ emailVerified: true }),
		);

		fireEvent.change(await screen.findByLabelText("Title"), {
			target: { value: "Evening Ghazal" },
		});
		fireEvent.change(screen.getByLabelText("Poem body"), {
			target: { value: "دل کی بات لبوں پر ہے\nشام کا رنگ نظر میں ہے" },
		});

		fireEvent.click(screen.getByRole("button", { name: "Publish poem" }));
		expect(await screen.findByText("Title rejected by server.")).toBeTruthy();

		fireEvent.click(screen.getByRole("button", { name: "Publish poem" }));
		await waitFor(() => {
			expect(screen.getByTestId("location-probe").textContent).toBe(
				`/p/${publishedPoem.id}`,
			);
		});
		expect(
			await screen.findByText(
				"Poem published. Urdu was added to your profile languages.",
			),
		).toBeTruthy();
		expect(
			window.sessionStorage.getItem(
				draftStorageKey(DEFAULT_USER_ID, undefined),
			),
		).toBeNull();
	});

	it("F-10/F-11/F-17: scopes drafts by userId, seeds poem cache on draft create, applies lang-ur on Urdu title, and aborts submit on invalid hashtag", async () => {
		const otherUserId = "0194f2a8-9999-7d3e-8f4a-5b6c7d8e9999";
		writeDraftBackup(otherUserId, undefined, {
			title: "Other User Secret Draft",
			content: "Private lines from another account",
			language: "en",
			secondaryLanguages: [],
			hashtags: [],
			dirOverride: null,
		});

		const createdDraft = makePoem({
			id: "0194f2a8-f010-7d3e-8f4a-5b6c7d8e9f99",
			title: "شام غزل",
			content: "دل کی بات لبوں پر ہے\nشام کا رنگ نظر میں ہے",
			language: "ur",
			status: "draft",
		});

		let createCalls = 0;
		const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
			const url = requestUrl(input);
			const method = requestMethod(input, init);
			if (url.endsWith("/api/v1/languages")) {
				return jsonResponse({ data: SAMPLE_LANGUAGES });
			}
			if (url.endsWith("/api/v1/poems") && method === "POST") {
				createCalls += 1;
				return jsonResponse({ data: createdDraft }, 201);
			}
			if (
				url.endsWith(`/api/v1/poems/${createdDraft.id}`) &&
				method === "GET"
			) {
				return jsonResponse({ data: createdDraft });
			}
			return errorResponse("NOT_FOUND", "Not found", 404);
		});

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});
		const qc = new QueryClient({
			defaultOptions: { queries: { retry: false } },
		});

		render(
			<AppProviders
				queryClient={qc}
				apiClient={client}
				initialSession={makeSession()}
				skipInitialRefresh
			>
				<MemoryRouter initialEntries={["/write"]}>
					<LocationProbe />
					<AppRoutes />
				</MemoryRouter>
			</AppProviders>,
		);

		const titleInput = (await screen.findByLabelText(
			"Title",
		)) as HTMLInputElement;
		// User A must NOT see User B's draft restore banner
		expect(
			screen.queryByText("Unsaved draft found in this session"),
		).toBeNull();

		// Switch language to Urdu -> title input uses lang-ur font class (F-11)
		fireEvent.change(screen.getByLabelText("Primary language"), {
			target: { value: "ur" },
		});
		expect(titleInput.className).toContain("lang-ur");

		fireEvent.change(titleInput, { target: { value: createdDraft.title } });
		fireEvent.change(screen.getByLabelText("Poem body"), {
			target: { value: createdDraft.content },
		});

		// F-17: invalid hashtag token in input aborts submit without calling POST /api/v1/poems
		const hashtagInput = screen.getByLabelText(/Hashtags/i);
		fireEvent.change(hashtagInput, { target: { value: "invalid tag" } });
		fireEvent.click(screen.getByRole("button", { name: "Save draft" }));
		expect(
			await screen.findByText(/Hashtags cannot contain spaces or #/i),
		).toBeTruthy();
		expect(createCalls).toBe(0);

		// Fix hashtag and save draft -> seeds ["poem", created.id, user.id] cache before navigating
		fireEvent.change(hashtagInput, { target: { value: "ghazal" } });
		fireEvent.click(screen.getByRole("button", { name: "Save draft" }));

		await waitFor(() => {
			expect(screen.getByTestId("location-probe").textContent).toBe(
				`/write/${createdDraft.id}`,
			);
		});
		expect(createCalls).toBe(1);
		expect(qc.getQueryData(["poem", createdDraft.id, DEFAULT_USER_ID])).toEqual(
			createdDraft,
		);
	});

	it("loads /write/:poemId, guards non-owner edits, patches edits, and filters DraftsDrawer", async () => {
		const ownDraft = makePoem({
			id: "0194f2a8-cccc-7d3e-8f4a-5b6c7d8e9f33",
			title: "Saved Draft",
		});
		const otherPoem = makePoem({
			id: "0194f2a8-dddd-7d3e-8f4a-5b6c7d8e9f44",
			author: {
				id: "0194f2a8-9999-7d3e-8f4a-5b6c7d8e9999",
				username: "other_poet",
				displayName: "Other Poet",
				avatarUrl: null,
				primaryLanguage: "en",
				isFollowing: false,
			},
		});
		const archivedPoem = makePoem({
			id: "0194f2a8-eeee-7d3e-8f4a-5b6c7d8e9f55",
			title: "Archived Piece",
			status: "archived",
		});

		const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
			const url = requestUrl(input);
			const method = requestMethod(input, init);
			if (url.endsWith("/api/v1/languages")) {
				return jsonResponse({ data: SAMPLE_LANGUAGES });
			}
			if (url.endsWith(`/api/v1/poems/${otherPoem.id}`) && method === "GET") {
				return jsonResponse({ data: otherPoem });
			}
			if (url.endsWith(`/api/v1/poems/${ownDraft.id}`) && method === "GET") {
				return jsonResponse({ data: ownDraft });
			}
			if (url.endsWith(`/api/v1/poems/${ownDraft.id}`) && method === "PATCH") {
				const body = await readJsonBody(input, init);
				return jsonResponse({
					data: { ...ownDraft, title: String(body.title ?? ownDraft.title) },
				});
			}
			if (url.includes("/api/v1/poems/mine")) {
				if (url.includes("status=archived")) {
					return jsonResponse({
						data: [archivedPoem],
						pagination: { hasMore: false },
					});
				}
				return jsonResponse({
					data: [ownDraft],
					pagination: { hasMore: false },
				});
			}
			return errorResponse("NOT_FOUND", "Not found", 404);
		});

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});

		// Non-owner guard
		renderEditor(`/write/${otherPoem.id}`, client);
		expect(await screen.findByText("Edit access restricted")).toBeTruthy();
		cleanup();

		// Owner edit + DraftsDrawer
		renderEditor(`/write/${ownDraft.id}`, client);
		const titleInput = (await screen.findByLabelText(
			"Title",
		)) as HTMLInputElement;
		expect(titleInput.value).toBe("Saved Draft");

		fireEvent.change(titleInput, { target: { value: "Refined Draft" } });
		fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
		expect(await screen.findByText("Changes saved.")).toBeTruthy();

		// Open Drafts & Poems drawer and switch tabs
		const drawer = screen.getByLabelText("My Drafts & Poems");
		fireEvent.click(within(drawer).getByRole("button", { name: "Browse" }));
		expect(await within(drawer).findByText("Saved Draft")).toBeTruthy();

		fireEvent.click(within(drawer).getByRole("tab", { name: "Archived" }));
		expect(await within(drawer).findByText("Archived Piece")).toBeTruthy();
		expect(
			within(drawer).getByRole("link", { name: "Edit" }).getAttribute("href"),
		).toBe(`/write/${archivedPoem.id}`);
		expect(
			within(drawer).getByRole("link", { name: "View" }).getAttribute("href"),
		).toBe(`/p/${archivedPoem.id}`);
	});
});
