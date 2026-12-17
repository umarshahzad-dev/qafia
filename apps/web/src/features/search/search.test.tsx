import {
	type ApiClient,
	type Language,
	type Poem,
	type WriterSummary,
	createApiClient,
} from "@qafia/api-client";
import { QueryClient } from "@tanstack/react-query";
import {
	act,
	cleanup,
	fireEvent,
	render,
	screen,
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
	{ code: "bn", name: "Bengali", nativeName: "বাংলা", direction: "ltr" },
	{ code: "ar", name: "Arabic", nativeName: "العربية", direction: "rtl" },
];

const SEARCH_POEM_1: Poem = {
	id: "0194f2a8-5000-7d3e-8f4a-5b6c7d8e9f01",
	author: {
		id: "0194f2a8-6000-7d3e-8f4a-5b6c7d8e9f01",
		username: "faiz_ahmed",
		displayName: "Faiz Ahmed",
		avatarUrl: null,
		primaryLanguage: "ur",
		isFollowing: false,
	},
	title: "صبحِ آزادی",
	content: "یہ داغ داغ اجالا یہ شب گزیدہ سحر",
	language: "ur",
	secondaryLanguages: [],
	hashtags: ["azadi"],
	status: "published",
	prosodyResult: {
		language: "ur",
		meter: { system: "urdu-bahar" },
		rhymeScheme: "AA",
		lineCount: 1,
		stanzaCount: 1,
	},
	likesCount: 9,
	commentsCount: 2,
	repostsCount: 1,
	isLiked: false,
	isReposted: false,
	publishedAt: "2026-12-16T00:00:00Z",
	createdAt: "2026-12-16T00:00:00Z",
	updatedAt: "2026-12-16T00:00:00Z",
};

const SEARCH_POEM_2: Poem = {
	...SEARCH_POEM_1,
	id: "0194f2a8-5000-7d3e-8f4a-5b6c7d8e9f02",
	title: "Dawn of Verse",
	content: "Lanterns along the quiet courtyard",
	language: "en",
};

const SEARCH_WRITER: WriterSummary = {
	id: "0194f2a8-7000-7d3e-8f4a-5b6c7d8e9f01",
	username: "parveen_s",
	displayName: "Parveen Shakir",
	avatarUrl: null,
	bio: "Soft rain and Urdu verse.",
	primaryLanguage: "ur",
	selectedLanguages: ["ur"],
	poemsCount: 6,
	followersCount: 40,
	isFollowing: false,
};

function jsonResponse(body: unknown, status = 200): Response {
	return new Response(JSON.stringify(body), {
		status,
		headers: { "Content-Type": "application/json" },
	});
}

function LocationSpy() {
	const location = useLocation();
	return (
		<output data-testid="search-location-spy">
			{`${location.pathname}${location.search}`}
		</output>
	);
}

function renderSearchAt(initialPath: string, apiClient: ApiClient) {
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
		defaultOptions: { queries: { retry: false } },
	});

	return render(
		<AppProviders
			queryClient={queryClient}
			apiClient={apiClient}
			initialSession={null}
			skipInitialRefresh
		>
			<MemoryRouter initialEntries={[initialPath]}>
				<LocationSpy />
				<AppRoutes />
			</MemoryRouter>
		</AppProviders>,
	);
}

describe("M1-6b Debounced Search Page (/search)", () => {
	beforeEach(() => {
		window.localStorage.clear();
	});

	afterEach(() => {
		vi.useRealTimers();
		cleanup();
		vi.restoreAllMocks();
	});

	it("renders Idle state initially, debounces search at 350ms, and supports immediate Enter submit", async () => {
		vi.useFakeTimers();
		const searchUrls: string[] = [];

		const fetchMock = vi
			.fn<typeof fetch>()
			.mockImplementation(async (input) => {
				const url = input instanceof Request ? input.url : String(input);
				if (url.includes("/api/v1/languages")) {
					return jsonResponse({ data: SAMPLE_LANGUAGES });
				}
				if (url.includes("/api/v1/search")) {
					searchUrls.push(url);
					return jsonResponse({
						data: {
							poems: [SEARCH_POEM_1],
							users: [SEARCH_WRITER],
							hasMoreUsers: false,
						},
						pagination: { hasMore: false },
					});
				}
				if (url.includes("/api/v1/trending")) {
					return jsonResponse({
						data: {
							language: "en",
							windowHours: 24,
							computedAt: "2026-12-17T00:00:00Z",
							hashtags: [],
							poems: [],
						},
					});
				}
				return jsonResponse({ data: [], pagination: { hasMore: false } });
			});

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});
		renderSearchAt("/search", client);

		expect(
			screen.getByText(
				"Enter a phrase, word, hashtag, or poet username to search.",
			),
		).toBeTruthy();

		const main = screen.getByRole("main");
		const input = within(main).getByRole("searchbox", {
			name: "Search poems and poets",
		});

		fireEvent.change(input, { target: { value: "azadi" } });
		await act(async () => {
			await vi.advanceTimersByTimeAsync(349);
		});
		expect(searchUrls).toHaveLength(0);

		await act(async () => {
			await vi.advanceTimersByTimeAsync(1);
		});
		expect(searchUrls).toHaveLength(1);
		expect(searchUrls[0]).toContain("q=azadi");
		expect(screen.getByTestId("search-location-spy").textContent).toBe(
			"/search?q=azadi",
		);

		fireEvent.change(input, { target: { value: "subh" } });
		fireEvent.submit(input.closest("form") as HTMLFormElement);
		await act(async () => {
			await vi.advanceTimersByTimeAsync(0);
		});
		expect(searchUrls.some((u) => u.includes("q=subh"))).toBe(true);
		expect(screen.getByTestId("search-location-spy").textContent).toBe(
			"/search?q=subh",
		);
	});

	it("handles All/Poems/Users tabs, See all poets shortcut, language filter, pagination, empty, and error+retry", async () => {
		const searchUrls: string[] = [];
		let failNext = false;

		const fetchMock = vi
			.fn<typeof fetch>()
			.mockImplementation(async (input) => {
				const url = input instanceof Request ? input.url : String(input);
				if (url.includes("/api/v1/languages")) {
					return jsonResponse({ data: SAMPLE_LANGUAGES });
				}
				if (url.includes("/api/v1/search")) {
					searchUrls.push(url);
					if (failNext) {
						return jsonResponse(
							{
								error: {
									code: "INTERNAL",
									message: "Search index temporarily unavailable.",
								},
							},
							503,
						);
					}
					if (url.includes("q=nothing")) {
						return jsonResponse({
							data: { poems: [], users: [], hasMoreUsers: false },
							pagination: { hasMore: false },
						});
					}
					if (url.includes("cursor=next-page")) {
						return jsonResponse({
							data: { poems: [SEARCH_POEM_2], users: [], hasMoreUsers: false },
							pagination: { hasMore: false },
						});
					}
					if (url.includes("type=users")) {
						return jsonResponse({
							data: { poems: [], users: [SEARCH_WRITER], hasMoreUsers: false },
							pagination: { hasMore: false },
						});
					}
					return jsonResponse({
						data: {
							poems: [SEARCH_POEM_1],
							users: [SEARCH_WRITER],
							hasMoreUsers: true,
						},
						pagination: { hasMore: true, nextCursor: "next-page" },
					});
				}
				if (url.includes("/api/v1/trending")) {
					return jsonResponse({
						data: {
							language: "en",
							windowHours: 24,
							computedAt: "2026-12-17T00:00:00Z",
							hashtags: [],
							poems: [],
						},
					});
				}
				return jsonResponse({ data: [], pagination: { hasMore: false } });
			});

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});
		renderSearchAt("/search?q=faiz", client);

		expect(await screen.findByText("صبحِ آزادی")).toBeTruthy();
		const main = screen.getByRole("main");
		expect(within(main).getByText("Parveen Shakir")).toBeTruthy();

		fireEvent.click(screen.getByRole("button", { name: "Load more" }));
		expect(await screen.findByText("Dawn of Verse")).toBeTruthy();

		fireEvent.click(screen.getByRole("button", { name: "See all poets" }));
		expect(screen.getByTestId("search-location-spy").textContent).toBe(
			"/search?q=faiz&type=users",
		);

		const langGroup = screen.getByRole("group", {
			name: "Filter search by language",
		});
		fireEvent.click(within(langGroup).getByRole("button", { name: "اردو" }));
		expect(screen.getByTestId("search-location-spy").textContent).toBe(
			"/search?q=faiz&type=users&language=ur",
		);

		failNext = true;
		fireEvent.click(screen.getByRole("tab", { name: "Poems" }));
		const alert = await within(main).findByRole("alert");
		expect(alert.textContent).toContain(
			"Search index temporarily unavailable.",
		);

		failNext = false;
		fireEvent.click(within(alert).getByRole("button", { name: "Retry" }));
		expect(await screen.findByText("صبحِ آزادی")).toBeTruthy();

		cleanup();
		renderSearchAt("/search?q=nothing", client);
		expect(
			await screen.findByText("No results found for “nothing”."),
		).toBeTruthy();
	});
});
