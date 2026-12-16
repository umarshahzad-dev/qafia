import {
	type ApiClient,
	type Collection,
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

const SAMPLE_LANGUAGES: Language[] = [
	{ code: "en", name: "English", nativeName: "English", direction: "ltr" },
	{ code: "ur", name: "Urdu", nativeName: "اردو", direction: "rtl" },
	{ code: "tr", name: "Turkish", nativeName: "Türkçe", direction: "ltr" },
];

const OWNER_ID = "0194f2a8-1b2c-7d3e-8f4a-5b6c7d8e9f01";
const OTHER_USER_ID = "0194f2a8-1b2c-7d3e-8f4a-5b6c7d8e9f02";
const COLLECTION_ID = "0194f2a8-2222-7d3e-8f4a-5b6c7d8e9f10";

function makeUser(overrides: Partial<PrivateUser> = {}): PrivateUser {
	return {
		id: OWNER_ID,
		username: "mir_taqi",
		displayName: "Mir Taqi",
		email: "poet@example.com",
		emailVerified: true,
		role: "user",
		theme: "system",
		interfaceLanguage: "en",
		primaryLanguage: "ur",
		selectedLanguages: ["ur", "en"],
		bio: "Classical ghazal poet",
		location: "Delhi",
		influences: ["Saadi"],
		avatarUrl: null,
		coverUrl: null,
		followersCount: 12,
		followingCount: 5,
		poemsCount: 3,
		createdAt: "2026-06-15T00:00:00Z",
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
		id: OWNER_ID,
		username: "mir_taqi",
		displayName: "Mir Taqi",
		bio: "Classical ghazal poet",
		location: "Delhi",
		influences: ["Saadi"],
		avatarUrl: null,
		coverUrl: null,
		primaryLanguage: "ur",
		selectedLanguages: ["ur", "en"],
		followersCount: 12,
		followingCount: 5,
		poemsCount: 3,
		isFollowing: false,
		createdAt: "2026-06-15T00:00:00Z",
		...overrides,
	};
}

function makeCollection(overrides: Partial<Collection> = {}): Collection {
	return {
		id: COLLECTION_ID,
		owner: {
			id: OWNER_ID,
			username: "mir_taqi",
			displayName: "Mir Taqi",
			avatarUrl: null,
			primaryLanguage: "ur",
			isFollowing: false,
		},
		name: "Autumn Ghazals",
		description: "Selected couplets on longing",
		isPublic: true,
		poemsCount: 1,
		createdAt: "2026-12-16T10:00:00Z",
		updatedAt: "2026-12-16T10:00:00Z",
		...overrides,
	};
}

function makePoem(overrides: Partial<Poem> = {}): Poem {
	return {
		id: "0194f2a8-3333-7d3e-8f4a-5b6c7d8e9f20",
		author: {
			id: OWNER_ID,
			username: "mir_taqi",
			displayName: "Mir Taqi",
			avatarUrl: null,
			primaryLanguage: "ur",
			isFollowing: false,
		},
		title: "شام غزل",
		content: [
			"شام کے سائے ڈھل رہے ہیں",
			"چراغ یاد کے جل رہے ہیں",
			"دل کی بستی اداس سی ہے",
			"لفظ کاغذ پہ چل رہے ہیں",
			"وقت کی دھار بہتی جائے",
			"خواب آنکھوں میں پل رہے ہیں",
			"ساتویں سطر مکمل منظر",
			"آخری شعر اب سنبھل رہے ہیں",
		].join("\n"),
		language: "ur",
		secondaryLanguages: [],
		hashtags: ["ghazal", "evening"],
		status: "published",
		prosodyResult: {
			language: "ur",
			lineCount: 8,
			stanzaCount: 1,
			rhymeScheme: "AA",
			meter: { system: "radif_qafia" },
		},
		likesCount: 4,
		commentsCount: 1,
		repostsCount: 0,
		isLiked: false,
		isReposted: false,
		publishedAt: "2026-12-16T09:00:00Z",
		createdAt: "2026-12-16T09:00:00Z",
		updatedAt: "2026-12-16T09:00:00Z",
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
				requestId: "req-test-1",
			},
		},
		status,
	);
}

function mockMatchMedia() {
	Object.defineProperty(window, "matchMedia", {
		writable: true,
		configurable: true,
		value: vi.fn().mockImplementation((query: string) => ({
			matches: false,
			media: query,
			onchange: null,
			addEventListener: vi.fn(),
			removeEventListener: vi.fn(),
			addListener: vi.fn(),
			removeListener: vi.fn(),
			dispatchEvent: vi.fn(),
		})),
	});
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
	return (
		<output data-testid="location-probe">
			{location.pathname}
			{location.search}
		</output>
	);
}

function renderWithRouter(
	initialPath: string,
	apiClient: ApiClient,
	options: { initialSession?: Session | null } = {},
) {
	mockMatchMedia();
	const queryClient = new QueryClient({
		defaultOptions: {
			queries: { retry: false },
		},
	});
	return render(
		<AppProviders
			queryClient={queryClient}
			apiClient={apiClient}
			initialSession={options.initialSession ?? null}
			skipInitialRefresh
		>
			<MemoryRouter initialEntries={[initialPath]}>
				<LocationProbe />
				<AppRoutes />
			</MemoryRouter>
		</AppProviders>,
	);
}

describe("Profile Collections Tab (/u/:username)", () => {
	beforeEach(() => {
		window.localStorage.clear();
	});

	afterEach(() => {
		cleanup();
		vi.restoreAllMocks();
	});

	it("renders loading skeleton, populated chapbooks with Private badge, and Load more pagination", async () => {
		let resolvePage1: (res: Response) => void = () => {};
		const page1Promise = new Promise<Response>((resolve) => {
			resolvePage1 = resolve;
		});

		const fetchMock = vi.fn<typeof fetch>((input) => {
			const url = requestUrl(input);
			if (url.endsWith("/api/v1/languages")) {
				return Promise.resolve(jsonResponse({ data: SAMPLE_LANGUAGES }));
			}
			if (url.endsWith("/api/v1/users/mir_taqi")) {
				return Promise.resolve(jsonResponse({ data: makePublicProfile() }));
			}
			if (url.includes("/api/v1/users/mir_taqi/collections")) {
				if (url.includes("cursor=cursor-1")) {
					return Promise.resolve(
						jsonResponse({
							data: [
								makeCollection({
									id: "0194f2a8-2222-7d3e-8f4a-5b6c7d8e9f12",
									name: "Public Anthology",
									isPublic: true,
									poemsCount: 3,
								}),
							],
							pagination: { hasMore: false },
						}),
					);
				}
				return page1Promise;
			}
			return Promise.resolve(errorResponse("NOT_FOUND", "Not found", 404));
		});
		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});

		renderWithRouter("/u/mir_taqi", client, {
			initialSession: makeSession(),
		});

		const main = screen.getByRole("main");
		await within(main).findByRole("heading", { name: "Mir Taqi" });
		fireEvent.click(within(main).getByRole("tab", { name: "Collections" }));

		const loading = within(main).getByLabelText("Loading collections");
		expect(loading.getAttribute("aria-busy")).toBe("true");

		resolvePage1(
			jsonResponse({
				data: [
					makeCollection({
						id: COLLECTION_ID,
						name: "Private Notebook",
						isPublic: false,
						poemsCount: 2,
					}),
				],
				pagination: { hasMore: true, nextCursor: "cursor-1" },
			}),
		);

		expect(await within(main).findByText("Private Notebook")).toBeTruthy();
		expect(within(main).getByText("Private")).toBeTruthy();
		expect(within(main).getByText("2 poems")).toBeTruthy();

		fireEvent.click(within(main).getByRole("button", { name: "Load more" }));
		expect(await within(main).findByText("Public Anthology")).toBeTruthy();
		expect(
			within(main).queryByRole("button", { name: "Load more" }),
		).toBeNull();
	});

	it("renders empty states for owner vs visitor and retries on error", async () => {
		let shouldFail = true;
		const fetchMock = vi.fn<typeof fetch>((input) => {
			const url = requestUrl(input);
			if (url.endsWith("/api/v1/languages")) {
				return Promise.resolve(jsonResponse({ data: SAMPLE_LANGUAGES }));
			}
			if (url.endsWith("/api/v1/users/mir_taqi")) {
				return Promise.resolve(jsonResponse({ data: makePublicProfile() }));
			}
			if (url.includes("/api/v1/users/mir_taqi/collections")) {
				if (shouldFail) {
					return Promise.resolve(
						errorResponse("INTERNAL_ERROR", "Temporary DB outage.", 500),
					);
				}
				return Promise.resolve(
					jsonResponse({ data: [], pagination: { hasMore: false } }),
				);
			}
			return Promise.resolve(errorResponse("NOT_FOUND", "Not found", 404));
		});
		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});

		renderWithRouter("/u/mir_taqi", client);
		const main = screen.getByRole("main");
		await within(main).findByRole("heading", { name: "Mir Taqi" });
		fireEvent.click(within(main).getByRole("tab", { name: "Collections" }));

		expect(await within(main).findByText("Temporary DB outage.")).toBeTruthy();
		shouldFail = false;
		fireEvent.click(within(main).getByRole("button", { name: "Retry" }));
		expect(
			await within(main).findByText("No public chapbooks yet."),
		).toBeTruthy();
		expect(
			within(main).queryByRole("button", { name: "New collection" }),
		).toBeNull();
	});

	it("guards New collection form when unverified, surfaces 422 limit error, and navigates on 201", async () => {
		let rejectWithLimit = true;
		const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
			const url = requestUrl(input);
			const method = requestMethod(input, init);
			if (url.endsWith("/api/v1/languages")) {
				return jsonResponse({ data: SAMPLE_LANGUAGES });
			}
			if (url.endsWith("/api/v1/users/mir_taqi")) {
				return jsonResponse({ data: makePublicProfile() });
			}
			if (
				url.includes("/api/v1/users/mir_taqi/collections") &&
				method === "GET"
			) {
				return jsonResponse({ data: [], pagination: { hasMore: false } });
			}
			if (url.endsWith("/api/v1/collections") && method === "POST") {
				if (rejectWithLimit) {
					return errorResponse(
						"VALIDATION_ERROR",
						"One or more fields are invalid.",
						422,
						{ collections: ["You can create at most 50 collections."] },
					);
				}
				const body = await readJsonBody(input, init);
				return jsonResponse(
					{
						data: makeCollection({
							id: COLLECTION_ID,
							name: String(body.name ?? ""),
							description: String(body.description ?? ""),
							isPublic: Boolean(body.isPublic),
							poemsCount: 0,
						}),
					},
					201,
				);
			}
			if (url.includes(`/api/v1/collections/${COLLECTION_ID}`)) {
				return jsonResponse({
					data: {
						collection: makeCollection({ name: "Winter Diwan", poemsCount: 0 }),
						poems: [],
					},
					pagination: { hasMore: false },
				});
			}
			return errorResponse("NOT_FOUND", "Not found", 404);
		});
		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});

		// Unverified user sees disabled form + verify-email hint.
		renderWithRouter("/u/mir_taqi", client, {
			initialSession: makeSession({ emailVerified: false }),
		});
		const mainUnver = screen.getByRole("main");
		await within(mainUnver).findByRole("heading", { name: "Mir Taqi" });
		fireEvent.click(
			within(mainUnver).getByRole("tab", { name: "Collections" }),
		);
		fireEvent.click(
			within(mainUnver).getByRole("button", { name: "New collection" }),
		);
		expect(
			within(mainUnver).getByText(
				"Verify your email address before creating a collection.",
			),
		).toBeTruthy();
		expect(
			(
				within(mainUnver).getByRole("button", {
					name: "Create chapbook",
				}) as HTMLButtonElement
			).disabled,
		).toBe(true);

		cleanup();

		// Verified user sees 422 limit error, then succeeds and navigates to /collections/:id.
		renderWithRouter("/u/mir_taqi", client, {
			initialSession: makeSession({ emailVerified: true }),
		});
		const main = screen.getByRole("main");
		await within(main).findByRole("heading", { name: "Mir Taqi" });
		fireEvent.click(within(main).getByRole("tab", { name: "Collections" }));
		fireEvent.click(
			within(main).getByRole("button", { name: "New collection" }),
		);
		fireEvent.change(within(main).getByLabelText("Title"), {
			target: { value: "Winter Diwan" },
		});
		fireEvent.click(
			within(main).getByRole("button", { name: "Create chapbook" }),
		);

		expect(
			await within(main).findByText("You can create at most 50 collections."),
		).toBeTruthy();

		rejectWithLimit = false;
		fireEvent.click(
			within(main).getByRole("button", { name: "Create chapbook" }),
		);

		await waitFor(() => {
			expect(screen.getByTestId("location-probe").textContent).toBe(
				`/collections/${COLLECTION_ID}`,
			);
		});
		expect(
			await within(main).findByRole("heading", { name: "Winter Diwan" }),
		).toBeTruthy();
	});
});

describe("Collection Detail Page (/collections/:collectionId)", () => {
	beforeEach(() => {
		window.localStorage.clear();
	});

	afterEach(() => {
		cleanup();
		vi.restoreAllMocks();
	});

	it("renders loading, dedicated 404 card, and error retry state", async () => {
		let mode: "loading" | "404" | "error" | "empty" = "404";
		const fetchMock = vi.fn<typeof fetch>((input) => {
			const url = requestUrl(input);
			if (url.endsWith("/api/v1/languages")) {
				return Promise.resolve(jsonResponse({ data: SAMPLE_LANGUAGES }));
			}
			if (url.includes(`/api/v1/collections/${COLLECTION_ID}`)) {
				if (mode === "404") {
					return Promise.resolve(
						errorResponse("NOT_FOUND", "Collection not found.", 404),
					);
				}
				if (mode === "error") {
					return Promise.resolve(
						errorResponse("INTERNAL_ERROR", "Backend unavailable.", 500),
					);
				}
				return Promise.resolve(
					jsonResponse({
						data: {
							collection: makeCollection({ poemsCount: 0 }),
							poems: [],
						},
						pagination: { hasMore: false },
					}),
				);
			}
			return Promise.resolve(errorResponse("NOT_FOUND", "Not found", 404));
		});
		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});

		renderWithRouter(`/collections/${COLLECTION_ID}`, client);
		const main = screen.getByRole("main");
		expect(
			within(main).getByLabelText("Loading chapbook").getAttribute("aria-busy"),
		).toBe("true");
		expect(
			await within(main).findByRole("heading", { name: "Chapbook not found" }),
		).toBeTruthy();

		cleanup();
		mode = "error";
		renderWithRouter(`/collections/${COLLECTION_ID}`, client);
		const mainErr = screen.getByRole("main");
		expect(
			await within(mainErr).findByText("Backend unavailable."),
		).toBeTruthy();
		mode = "empty";
		fireEvent.click(within(mainErr).getByRole("button", { name: "Retry" }));
		expect(
			await within(mainErr).findByText("No poems in this chapbook yet."),
		).toBeTruthy();
	});

	it("renders RTL poems with 6-line excerpt toggle and executes owner Add, Edit, Remove, and Delete flows", async () => {
		const urPoem = makePoem();
		const ownExtraPoem = makePoem({
			id: "0194f2a8-3333-7d3e-8f4a-5b6c7d8e9f21",
			title: "Konya Rain",
			language: "en",
			content: "Short two-line verse\nFalling softly on stone",
			hashtags: ["rain"],
		});
		const externalPoem = makePoem({
			id: "0194f2a8-3333-7d3e-8f4a-5b6c7d8e9f22",
			author: {
				id: OTHER_USER_ID,
				username: "ayse_tr",
				displayName: "Ayşe",
				avatarUrl: null,
				primaryLanguage: "tr",
				isFollowing: false,
			},
			title: "Akşam",
			language: "tr",
			content: "Akşam güneş batar\nŞiir başlar burada",
			hashtags: ["aksam"],
		});

		let currentCollection = makeCollection({ poemsCount: 1 });
		let currentPoems: Poem[] = [urPoem];

		const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
			const url = requestUrl(input);
			const method = requestMethod(input, init);
			if (url.endsWith("/api/v1/languages")) {
				return jsonResponse({ data: SAMPLE_LANGUAGES });
			}
			if (url.endsWith("/api/v1/users/mir_taqi")) {
				return jsonResponse({ data: makePublicProfile() });
			}
			if (url.includes("/api/v1/users/mir_taqi/collections")) {
				return jsonResponse({ data: [], pagination: { hasMore: false } });
			}
			if (url.includes("/api/v1/poems/mine")) {
				return jsonResponse({
					data: [urPoem, ownExtraPoem],
					pagination: { hasMore: false },
				});
			}
			if (
				url.endsWith(`/api/v1/collections/${COLLECTION_ID}/poems`) &&
				method === "POST"
			) {
				const body = await readJsonBody(input, init);
				const poemId = String(body.poemId ?? "");
				if (poemId === "invalid-id") {
					return errorResponse(
						"VALIDATION_ERROR",
						"One or more fields are invalid.",
						422,
						{ poemId: ["Must be a valid poem ID."] },
					);
				}
				const target = poemId === ownExtraPoem.id ? ownExtraPoem : externalPoem;
				if (!currentPoems.some((p) => p.id === target.id)) {
					currentPoems = [target, ...currentPoems];
					currentCollection = {
						...currentCollection,
						poemsCount: currentPoems.length,
					};
				}
				return jsonResponse({
					data: {
						collectionId: COLLECTION_ID,
						poemId: target.id,
						inCollection: true,
						poemsCount: currentPoems.length,
					},
				});
			}
			if (
				url.includes(`/api/v1/collections/${COLLECTION_ID}/poems/`) &&
				method === "DELETE"
			) {
				const poemId = url.split("/").pop() ?? "";
				currentPoems = currentPoems.filter((p) => p.id !== poemId);
				currentCollection = {
					...currentCollection,
					poemsCount: currentPoems.length,
				};
				return jsonResponse({
					data: {
						collectionId: COLLECTION_ID,
						poemId,
						inCollection: false,
						poemsCount: currentPoems.length,
					},
				});
			}
			if (url.includes(`/api/v1/collections/${COLLECTION_ID}`)) {
				if (method === "GET") {
					return jsonResponse({
						data: {
							collection: currentCollection,
							poems: currentPoems,
						},
						pagination: { hasMore: false },
					});
				}
				if (method === "PATCH") {
					const body = await readJsonBody(input, init);
					currentCollection = {
						...currentCollection,
						name: String(body.name ?? currentCollection.name),
						description: String(
							body.description ?? currentCollection.description,
						),
						isPublic: Boolean(body.isPublic),
					};
					return jsonResponse({ data: currentCollection });
				}
				if (method === "DELETE") {
					return new Response(null, { status: 204 });
				}
			}
			return errorResponse("NOT_FOUND", "Not found", 404);
		});
		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});

		renderWithRouter(`/collections/${COLLECTION_ID}`, client, {
			initialSession: makeSession(),
		});

		const main = screen.getByRole("main");
		expect(
			await within(main).findByRole("heading", { name: "Autumn Ghazals" }),
		).toBeTruthy();

		// RTL poem card + 6-line excerpt expand/collapse.
		const titleEl = within(main).getByRole("heading", { name: "شام غزل" });
		expect(titleEl.getAttribute("lang")).toBe("ur");
		expect(titleEl.getAttribute("dir")).toBe("rtl");
		expect(within(main).queryByText("آخری شعر اب سنبھل رہے ہیں")).toBeNull();

		const expandBtn = within(main).getByRole("button", {
			name: "Read full poem",
		});
		expect(expandBtn.getAttribute("aria-expanded")).toBe("false");
		fireEvent.click(expandBtn);
		expect(within(main).getByText(/آخری شعر اب سنبھل رہے ہیں/)).toBeTruthy();
		const collapseBtn = within(main).getByRole("button", { name: "Show less" });
		expect(collapseBtn.getAttribute("aria-expanded")).toBe("true");
		fireEvent.click(collapseBtn);
		expect(within(main).queryByText("آخری شعر اب سنبھل رہے ہیں")).toBeNull();

		// Add poem via own-poems picker.
		fireEvent.click(within(main).getByRole("button", { name: "Add poem" }));
		const dialog1 = await screen.findByRole("dialog");
		expect(await within(dialog1).findByText("Konya Rain")).toBeTruthy();
		const addButtons = within(dialog1).getAllByRole("button", {
			name: /^Add$/,
		});
		const firstAdd = addButtons[0];
		expect(firstAdd).toBeTruthy();
		if (firstAdd) {
			fireEvent.click(firstAdd);
		}
		expect(await within(main).findByText("Konya Rain")).toBeTruthy();

		// Add poem via Poem ID input (invalid 422 then valid).
		fireEvent.click(within(main).getByRole("button", { name: "Add poem" }));
		const dialog2 = await screen.findByRole("dialog");
		const idInput = within(dialog2).getByLabelText(
			"Or add any published poem by ID",
		);
		fireEvent.change(idInput, { target: { value: "invalid-id" } });
		fireEvent.click(within(dialog2).getByRole("button", { name: "Add by ID" }));
		expect(
			await within(dialog2).findByText("Must be a valid poem ID."),
		).toBeTruthy();

		fireEvent.change(idInput, { target: { value: externalPoem.id } });
		fireEvent.click(within(dialog2).getByRole("button", { name: "Add by ID" }));
		expect(await within(main).findByText("Akşam")).toBeTruthy();

		// Edit chapbook -> Private badge appears.
		fireEvent.click(within(main).getByRole("button", { name: "Edit" }));
		const editDialog = await screen.findByRole("dialog");
		fireEvent.change(within(editDialog).getByLabelText("Title"), {
			target: { value: "Private Diwan" },
		});
		fireEvent.click(
			within(editDialog).getByLabelText(
				"Public chapbook (visible on your profile)",
			),
		);
		fireEvent.click(
			within(editDialog).getByRole("button", { name: "Save changes" }),
		);
		expect(
			await within(main).findByRole("heading", { name: "Private Diwan" }),
		).toBeTruthy();
		expect(within(main).getByText("Private")).toBeTruthy();

		// Remove one poem.
		const removeButtons = within(main).getAllByRole("button", {
			name: "Remove",
		});
		const firstRemove = removeButtons[0];
		expect(firstRemove).toBeTruthy();
		if (firstRemove) {
			fireEvent.click(firstRemove);
		}
		await waitFor(() => {
			expect(within(main).queryByText("Akşam")).toBeNull();
		});

		// Delete chapbook -> redirects to /u/mir_taqi.
		fireEvent.click(within(main).getByRole("button", { name: "Delete" }));
		const deleteDialog = await screen.findByRole("dialog");
		fireEvent.click(
			within(deleteDialog).getByRole("button", { name: "Confirm delete" }),
		);
		await waitFor(() => {
			expect(screen.getByTestId("location-probe").textContent).toBe(
				"/u/mir_taqi",
			);
		});
	});
});
