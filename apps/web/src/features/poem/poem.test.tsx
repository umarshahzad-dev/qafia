import {
	type ApiClient,
	type CollectionDetail,
	type Language,
	type Poem,
	type PrivateUser,
	type PublicProfile,
	type Session,
	createApiClient,
} from "@qafia/api-client";
import { QueryClient } from "@tanstack/react-query";
import {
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
import {
	renderPoemCardToCanvas,
	waitForPoemFonts,
} from "../../shared/poemCardCanvas";
import { draftStorageKey, writeDraftBackup } from "../editor/draftStorage";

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

function makePublicProfile(
	overrides: Partial<PublicProfile> = {},
): PublicProfile {
	return {
		id: "0194f2a8-1b2c-7d3e-8f4a-5b6c7d8e9f01",
		username: "mir_taqi",
		displayName: "Mir Taqi",
		bio: "Poet bio",
		location: "Delhi",
		influences: [],
		avatarUrl: null,
		coverUrl: null,
		primaryLanguage: "ur",
		selectedLanguages: ["en", "ur"],
		followersCount: 1,
		followingCount: 1,
		poemsCount: 1,
		isFollowing: false,
		createdAt: "2026-12-15T00:00:00Z",
		...overrides,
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
			primaryLanguage: "ur",
			isFollowing: false,
		},
		title: "An Evening Ghazal",
		content:
			"دل کی بات لبوں پر ہے\nشام کا رنگ نظر میں ہے\n\nچاند کھلا ہے آنگن میں\nدرد کا گیت سحر میں ہے",
		language: "ur",
		secondaryLanguages: ["en"],
		hashtags: ["ghazal", "evening"],
		status: "published",
		prosodyResult: {
			language: "ur",
			lineCount: 4,
			stanzaCount: 2,
			rhymeScheme: "AA BA",
			formHint: "ghazal",
			radif: "ہے",
			qafiaStems: ["لبوں", "نظر", "سحر"],
			isMatla: true,
			meter: {
				system: "radif_qafia",
				syllablesPerLine: [8, 8, 8, 8],
			},
		},
		likesCount: 0,
		commentsCount: 0,
		repostsCount: 0,
		isLiked: false,
		isReposted: false,
		publishedAt: "2026-12-16T10:00:00Z",
		createdAt: "2026-12-16T09:00:00Z",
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
): Response {
	return jsonResponse(
		{
			error: {
				code,
				message,
				requestId: "req-poem-1",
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

function LocationProbe() {
	const location = useLocation();
	return <output data-testid="location-probe">{location.pathname}</output>;
}

function renderAt(
	initialPath: string,
	apiClient: ApiClient,
	initialSession: Session | null = null,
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

describe("Poem Reader (/p/:poemId), ProsodyPanel & ShareCardModal", () => {
	afterEach(() => {
		cleanup();
		vi.restoreAllMocks();
	});

	it("renders loading, 404, error+retry, and populated states with RTL stanza layout and ProsodyPanel", async () => {
		// Loading state
		const pendingClient = createApiClient("http://localhost:8080/api/v1", {
			fetch: vi.fn<typeof fetch>(() => new Promise(() => {})),
		});
		renderAt("/p/0194f2a8-1111-7d3e-8f4a-5b6c7d8e9f01", pendingClient);
		expect(
			screen.getByLabelText("Loading poem").getAttribute("aria-busy"),
		).toBe("true");
		cleanup();

		// 404 state
		const notFoundClient = createApiClient("http://localhost:8080/api/v1", {
			fetch: vi.fn<typeof fetch>(() =>
				Promise.resolve(errorResponse("NOT_FOUND", "Poem not found.", 404)),
			),
		});
		renderAt("/p/0194f2a8-1111-7d3e-8f4a-5b6c7d8e9f01", notFoundClient);
		expect(
			await screen.findByRole("heading", { name: "Poem not found" }),
		).toBeTruthy();
		cleanup();

		// Error -> Retry -> Populated state
		const poem = makePoem();
		let poemCalls = 0;
		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: vi.fn<typeof fetch>((input) => {
				const url = requestUrl(input);
				if (url.endsWith("/api/v1/languages")) {
					return Promise.resolve(jsonResponse({ data: SAMPLE_LANGUAGES }));
				}
				poemCalls += 1;
				if (poemCalls === 1) {
					return Promise.resolve(
						errorResponse("SERVICE_UNAVAILABLE", "Database unavailable.", 503),
					);
				}
				return Promise.resolve(jsonResponse({ data: poem }));
			}),
		});

		renderAt(`/p/${poem.id}`, client);
		const alert = await screen.findByRole("alert");
		expect(alert.textContent).toContain("Database unavailable.");
		fireEvent.click(screen.getByRole("button", { name: "Retry" }));

		expect(
			await screen.findByRole("heading", { name: "An Evening Ghazal" }),
		).toBeTruthy();
		const stanzaPara = screen.getByText(/دل کی بات لبوں پر ہے/);
		const bodyContainer = stanzaPara.parentElement;
		expect(bodyContainer?.getAttribute("lang")).toBe("ur");
		expect(bodyContainer?.getAttribute("dir")).toBe("rtl");
		expect(bodyContainer?.className).toContain("lang-ur");
		expect(bodyContainer?.className).toContain("max-w-[65ch]");

		// Prosody panel & syllable breakdown toggle
		expect(screen.getByText("Radif")).toBeTruthy();
		expect(screen.getByText("Matla")).toBeTruthy();
		fireEvent.click(
			screen.getByRole("button", { name: /Show line syllables/i }),
		);
		expect(screen.getByText("Line 1")).toBeTruthy();
	});

	it("renders language-specific ProsodyPanel details for Turkish, Bengali, and Arabic", async () => {
		const trPoem = makePoem({
			id: "0194f2a8-2222-7d3e-8f4a-5b6c7d8e9f02",
			language: "tr",
			title: "Konya Akşamı",
			content:
				"Akşam oldu gökyüzü kızıla boyandı\nGönlümdeki sızı sessizce uyandı",
			prosodyResult: {
				language: "tr",
				lineCount: 2,
				stanzaCount: 1,
				rhymeScheme: "AA",
				redif: "yandı",
				uyakStems: ["bo", "u"],
				meter: {
					system: "hece",
					pattern: "13",
					caesura: "6+7",
					syllablesPerLine: [13, 13],
				},
			},
		});

		const arPoem = makePoem({
			id: "0194f2a8-3333-7d3e-8f4a-5b6c7d8e9f03",
			language: "ar",
			title: "في سكون الليل",
			content: "في سكون الليل يغني القمر\nعلى ضفاف النهر يسري السهر",
			prosodyResult: {
				language: "ar",
				lineCount: 2,
				stanzaCount: 1,
				rhymeScheme: "AA",
				formHint: "qasida",
				rawi: "ر",
				qafiaStems: ["القمر", "السهر"],
				isMatla: true,
				meter: { system: "qafiya_rawi", syllablesPerLine: [10, 10] },
			},
		});

		const legacyArPoem = makePoem({
			id: "0194f2a8-4444-7d3e-8f4a-5b6c7d8e9f04",
			language: "ar",
			title: "قصيدة قديمة",
			content: "سطر أول من قصيدة\nسطر ثان من قصيدة",
			prosodyResult: {
				language: "ar",
				lineCount: 2,
				stanzaCount: 1,
				rhymeScheme: "",
				meter: { system: "pending_m2" },
			},
		});

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: vi.fn<typeof fetch>((input) => {
				const url = requestUrl(input);
				if (url.endsWith("/api/v1/languages")) {
					return Promise.resolve(jsonResponse({ data: SAMPLE_LANGUAGES }));
				}
				if (url.endsWith(`/api/v1/poems/${trPoem.id}`)) {
					return Promise.resolve(jsonResponse({ data: trPoem }));
				}
				if (url.endsWith(`/api/v1/poems/${legacyArPoem.id}`)) {
					return Promise.resolve(jsonResponse({ data: legacyArPoem }));
				}
				return Promise.resolve(jsonResponse({ data: arPoem }));
			}),
		});

		renderAt(`/p/${trPoem.id}`, client);
		expect(
			await screen.findByText("Hece Meter", { exact: false }),
		).toBeTruthy();
		expect(screen.getByText("6+7")).toBeTruthy();
		expect(screen.getByText("Redif")).toBeTruthy();
		expect(screen.getByText("Uyak stems")).toBeTruthy();
		cleanup();

		renderAt(`/p/${arPoem.id}`, client);
		expect(
			await screen.findByText("Arabic Qafiya & Rawi", { exact: false }),
		).toBeTruthy();
		expect(screen.getByText("Rawi")).toBeTruthy();
		expect(screen.getByText("Rhyme")).toBeTruthy();
		expect(screen.getByText("AA")).toBeTruthy();
		expect(screen.getByText("Qafia stems")).toBeTruthy();
		expect(screen.getByText("القمر")).toBeTruthy();
		expect(screen.getByText("السهر")).toBeTruthy();
		cleanup();

		renderAt(`/p/${legacyArPoem.id}`, client);
		expect(
			await screen.findByText("Arabic Prosody (Legacy)", { exact: false }),
		).toBeTruthy();
	});

	it("executes owner lifecycle actions (Unpublish, Publish, Archive, Delete) and hides Share Card on drafts", async () => {
		let currentPoem = makePoem({ status: "published" });

		const fetchMock = vi.fn<typeof fetch>((input, init) => {
			const url = requestUrl(input);
			const method = requestMethod(input, init);
			if (url.endsWith("/api/v1/languages")) {
				return Promise.resolve(jsonResponse({ data: SAMPLE_LANGUAGES }));
			}
			if (url.endsWith(`/api/v1/poems/${currentPoem.id}`) && method === "GET") {
				return Promise.resolve(jsonResponse({ data: currentPoem }));
			}
			if (url.endsWith(`/api/v1/poems/${currentPoem.id}/unpublish`)) {
				currentPoem = { ...currentPoem, status: "draft", publishedAt: null };
				return Promise.resolve(jsonResponse({ data: currentPoem }));
			}
			if (url.endsWith(`/api/v1/poems/${currentPoem.id}/publish`)) {
				currentPoem = {
					...currentPoem,
					status: "published",
					publishedAt: "2026-12-16T12:00:00Z",
				};
				return Promise.resolve(jsonResponse({ data: currentPoem }));
			}
			if (url.endsWith(`/api/v1/poems/${currentPoem.id}/archive`)) {
				currentPoem = { ...currentPoem, status: "archived" };
				return Promise.resolve(jsonResponse({ data: currentPoem }));
			}
			if (
				url.endsWith(`/api/v1/poems/${currentPoem.id}`) &&
				method === "DELETE"
			) {
				return Promise.resolve(new Response(null, { status: 204 }));
			}
			if (url.endsWith("/api/v1/users/mir_taqi")) {
				return Promise.resolve(jsonResponse({ data: makePublicProfile() }));
			}
			if (url.includes("/api/v1/users/mir_taqi/poems")) {
				return Promise.resolve(
					jsonResponse({ data: [], pagination: { hasMore: false } }),
				);
			}
			return Promise.resolve(errorResponse("NOT_FOUND", "Not found", 404));
		});

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});
		renderAt(`/p/${currentPoem.id}`, client, makeSession());

		expect(
			await screen.findByRole("button", { name: "Share Card" }),
		).toBeTruthy();

		// Unpublish -> hides Share Card
		fireEvent.click(screen.getByRole("button", { name: "Unpublish" }));
		expect(await screen.findByText("Poem moved back to drafts.")).toBeTruthy();
		expect(screen.queryByRole("button", { name: "Share Card" })).toBeNull();

		// Publish -> shows Share Card again
		fireEvent.click(screen.getByRole("button", { name: "Publish" }));
		expect(await screen.findByText("Poem published.")).toBeTruthy();
		expect(screen.getByRole("button", { name: "Share Card" })).toBeTruthy();

		// Archive
		fireEvent.click(screen.getByRole("button", { name: "Archive" }));
		expect(await screen.findByText("Poem archived.")).toBeTruthy();

		// Seed a user-scoped draft backup to verify F-10 purge on poem delete
		const ownerId = currentPoem.author.id;
		writeDraftBackup(ownerId, currentPoem.id, {
			title: "Stale Draft",
			content: "Should be purged on poem delete",
			language: "ur",
			secondaryLanguages: [],
			hashtags: [],
			dirOverride: null,
		});

		// Delete modal -> redirect to profile & purge draft backup
		fireEvent.click(screen.getByRole("button", { name: "Delete" }));
		const dialog = await screen.findByRole("dialog");
		fireEvent.click(
			within(dialog).getByRole("button", { name: "Delete permanently" }),
		);
		await waitFor(() => {
			expect(screen.getByTestId("location-probe").textContent).toBe(
				"/u/mir_taqi",
			);
		});
		expect(
			window.sessionStorage.getItem(draftStorageKey(ownerId, currentPoem.id)),
		).toBeNull();
	});

	it("opens ShareCardModal, toggles 1080x1350 / 1200x630 and Parchment / Charcoal Ink, caps excerpt at 12 lines, and downloads PNG", async () => {
		const longLines = Array.from(
			{ length: 16 },
			(_, idx) => `Line ${idx + 1} of the verse`,
		).join("\n");
		const poem = makePoem({ content: longLines });

		const mockCtx = {
			fillStyle: "",
			strokeStyle: "",
			lineWidth: 1,
			font: "",
			textBaseline: "top",
			direction: "ltr",
			textAlign: "left",
			fillRect: vi.fn(),
			strokeRect: vi.fn(),
			fillText: vi.fn(),
			measureText: vi.fn((text: string) => ({ width: text.length * 10 })),
		};
		vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(
			mockCtx as unknown as CanvasRenderingContext2D,
		);
		const toBlobSpy = vi
			.spyOn(HTMLCanvasElement.prototype, "toBlob")
			.mockImplementation((callback) => {
				callback(new Blob(["png-bytes"], { type: "image/png" }));
			});
		const createUrlSpy = vi
			.spyOn(URL, "createObjectURL")
			.mockReturnValue("blob:qafia-card");
		const revokeUrlSpy = vi
			.spyOn(URL, "revokeObjectURL")
			.mockImplementation(() => {});
		const clickSpy = vi
			.spyOn(HTMLAnchorElement.prototype, "click")
			.mockImplementation(() => {});

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: vi.fn<typeof fetch>((input) => {
				if (requestUrl(input).endsWith("/api/v1/languages")) {
					return Promise.resolve(jsonResponse({ data: SAMPLE_LANGUAGES }));
				}
				return Promise.resolve(jsonResponse({ data: poem }));
			}),
		});

		renderAt(`/p/${poem.id}`, client);
		fireEvent.click(await screen.findByRole("button", { name: "Share Card" }));

		const dialog = await screen.findByRole("dialog");
		expect(
			within(dialog).getByText("1080 × 1350 px (PNG)", { exact: false }),
		).toBeTruthy();

		// Switch to Landscape & Charcoal Ink
		fireEvent.click(within(dialog).getByRole("button", { name: /Landscape/i }));
		fireEvent.click(
			within(dialog).getByRole("button", { name: "Charcoal Ink" }),
		);
		expect(
			await within(dialog).findByText("1200 × 630 px (PNG)", { exact: false }),
		).toBeTruthy();

		// Attempting to set End line to 16 from Start line 1 caps at 12
		const endInput = within(dialog).getByLabelText(
			"End line",
		) as HTMLInputElement;
		fireEvent.change(endInput, { target: { value: "16" } });
		expect(endInput.value).toBe("12");

		// Download PNG (F-16: revokeObjectURL deferred via setTimeout 1000ms)
		fireEvent.click(
			within(dialog).getByRole("button", { name: "Download PNG" }),
		);
		await waitFor(() => {
			expect(toBlobSpy).toHaveBeenCalled();
			expect(createUrlSpy).toHaveBeenCalled();
			expect(clickSpy).toHaveBeenCalled();
		});
		expect(revokeUrlSpy).not.toHaveBeenCalled();
		await waitFor(
			() => {
				expect(revokeUrlSpy).toHaveBeenCalledWith("blob:qafia-card");
			},
			{ timeout: 2000 },
		);
	});

	it("F-11: waitForPoemFonts passes sample text + weights, Urdu canvas title uses >=2.0 line-height, and DOM non-Latin titles use poemFontClass", async () => {
		const loadMock = vi.fn().mockResolvedValue([]);
		const origFonts = Object.getOwnPropertyDescriptor(document, "fonts");
		Object.defineProperty(document, "fonts", {
			configurable: true,
			value: { load: loadMock, ready: Promise.resolve() },
		});
		try {
			await waitForPoemFonts("ur", "شام غزل دل کی بات");
			expect(loadMock).toHaveBeenCalledWith(
				'600 42px "Noto Nastaliq Urdu", serif',
				"شام غزل دل کی بات",
			);
			expect(loadMock).toHaveBeenCalledWith(
				'400 32px "Noto Nastaliq Urdu", serif',
				"شام غزل دل کی بات",
			);
			expect(loadMock).toHaveBeenCalledWith(
				'600 24px "Manrope"',
				"شام غزل دل کی بات",
			);
		} finally {
			if (origFonts) {
				Object.defineProperty(document, "fonts", origFonts);
			} else {
				Reflect.deleteProperty(document, "fonts");
			}
		}

		// Verify Urdu canvas title line spacing >= 2.0 * titleFontSize (42px -> >= 84px)
		const fillTextCalls: Array<{ text: string; y: number }> = [];
		const mockCtx = {
			fillStyle: "",
			strokeStyle: "",
			lineWidth: 1,
			font: "",
			textBaseline: "top",
			direction: "ltr",
			textAlign: "left",
			fillRect: vi.fn(),
			strokeRect: vi.fn(),
			fillText: vi.fn((text: string, _x: number, y: number) => {
				fillTextCalls.push({ text, y });
			}),
			measureText: vi.fn((text: string) => ({ width: text.length * 40 })),
		};
		const canvas = document.createElement("canvas");
		vi.spyOn(canvas, "getContext").mockReturnValue(
			mockCtx as unknown as CanvasRenderingContext2D,
		);
		renderPoemCardToCanvas(canvas, {
			title: "شام غزل اور دل کی باتیں لمبا عنوان",
			lines: ["دل کی بات لبوں پر ہے"],
			language: "ur",
			authorDisplayName: "Mir Taqi",
			authorUsername: "mir_taqi",
			aspect: "portrait",
			theme: "parchment",
		});
		expect(fillTextCalls.length).toBeGreaterThanOrEqual(2);
		const firstY = fillTextCalls[0]?.y ?? 0;
		const secondY = fillTextCalls[1]?.y ?? 0;
		expect(secondY - firstY).toBeGreaterThanOrEqual(84);

		// Verify DOM title in reader uses lang-ur for Urdu
		const urPoem = makePoem({ language: "ur", title: "شام غزل" });
		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: vi.fn<typeof fetch>((input) => {
				if (requestUrl(input).endsWith("/api/v1/languages")) {
					return Promise.resolve(jsonResponse({ data: SAMPLE_LANGUAGES }));
				}
				return Promise.resolve(jsonResponse({ data: urPoem }));
			}),
		});
		renderAt(`/p/${urPoem.id}`, client);
		const heading = await screen.findByRole("heading", { name: "شام غزل" });
		expect(heading.className).toContain("lang-ur");
	});

	it("renders ProfilePoemsTab with language filtering, links to /p/:poemId, and links CollectionPoemCard titles to /p/:poemId", async () => {
		const urPoem = makePoem({
			id: "0194f2a8-1111-7d3e-8f4a-5b6c7d8e9f01",
			title: "Urdu Couplet",
			language: "ur",
		});
		const enPoem = makePoem({
			id: "0194f2a8-2222-7d3e-8f4a-5b6c7d8e9f02",
			title: "English Sonnet",
			language: "en",
			content:
				"Soft rain falls on evening stone\nAnd twilight lingers on alone",
		});
		const collectionDetail: CollectionDetail = {
			collection: {
				id: "0194f2a8-9999-7d3e-8f4a-5b6c7d8e9f99",
				name: "Night Chapbook",
				description: "Selected verses",
				isPublic: true,
				poemsCount: 1,
				owner: {
					id: urPoem.author.id,
					username: "mir_taqi",
					displayName: "Mir Taqi",
					avatarUrl: null,
					primaryLanguage: "ur",
					isFollowing: false,
				},
				createdAt: "2026-12-15T00:00:00Z",
				updatedAt: "2026-12-15T00:00:00Z",
			},
			poems: [urPoem],
		};

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: vi.fn<typeof fetch>((input) => {
				const url = requestUrl(input);
				if (url.endsWith("/api/v1/languages")) {
					return Promise.resolve(jsonResponse({ data: SAMPLE_LANGUAGES }));
				}
				if (url.endsWith("/api/v1/users/mir_taqi")) {
					return Promise.resolve(jsonResponse({ data: makePublicProfile() }));
				}
				if (url.includes("/api/v1/users/mir_taqi/poems")) {
					if (url.includes("language=en")) {
						return Promise.resolve(
							jsonResponse({ data: [enPoem], pagination: { hasMore: false } }),
						);
					}
					return Promise.resolve(
						jsonResponse({
							data: [urPoem, enPoem],
							pagination: { hasMore: false },
						}),
					);
				}
				if (
					url.includes(`/api/v1/collections/${collectionDetail.collection.id}`)
				) {
					return Promise.resolve(
						jsonResponse({
							data: collectionDetail,
							pagination: { hasMore: false },
						}),
					);
				}
				return Promise.resolve(errorResponse("NOT_FOUND", "Not found", 404));
			}),
		});

		renderAt("/u/mir_taqi", client);
		const urLink = await screen.findByRole("link", { name: "Urdu Couplet" });
		expect(urLink.getAttribute("href")).toBe(`/p/${urPoem.id}`);
		expect(
			screen.getByRole("link", { name: "English Sonnet" }).getAttribute("href"),
		).toBe(`/p/${enPoem.id}`);

		const filterGroup = screen.getByRole("group", {
			name: "Filter poems by language",
		});
		fireEvent.click(
			within(filterGroup).getByRole("button", { name: "English" }),
		);
		await waitFor(() => {
			expect(screen.queryByRole("link", { name: "Urdu Couplet" })).toBeNull();
		});
		expect(
			await screen.findByRole("link", { name: "English Sonnet" }),
		).toBeTruthy();

		cleanup();
		renderAt(`/collections/${collectionDetail.collection.id}`, client);
		const colPoemLink = await screen.findByRole("link", {
			name: "Urdu Couplet",
		});
		expect(colPoemLink.getAttribute("href")).toBe(`/p/${urPoem.id}`);
		expect(screen.getByRole("button", { name: "Share Card" })).toBeTruthy();
	});
});
