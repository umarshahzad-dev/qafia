import {
	type ApiClient,
	type FollowingFeedItem,
	type Language,
	type Poem,
	type PrivateUser,
	type Session,
	type Trending,
	type WriterSummary,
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
	{ code: "bn", name: "Bengali", nativeName: "বাংলা", direction: "ltr" },
	{ code: "ar", name: "Arabic", nativeName: "العربية", direction: "rtl" },
];

const POEM_EN: Poem = {
	id: "0194f2a8-1000-7d3e-8f4a-5b6c7d8e9f01",
	author: {
		id: "0194f2a8-2000-7d3e-8f4a-5b6c7d8e9f01",
		username: "ada_verse",
		displayName: "Ada Lovelace",
		avatarUrl: null,
		primaryLanguage: "en",
		isFollowing: false,
	},
	title: "Morning Ink",
	content:
		"Line one\nLine two\nLine three\nLine four\nLine five\nLine six\nLine seven",
	language: "en",
	secondaryLanguages: [],
	hashtags: ["morning", "ink"],
	status: "published",
	prosodyResult: {
		language: "en",
		meter: { system: "english-stress" },
		rhymeScheme: "ABAB",
		lineCount: 7,
		stanzaCount: 1,
	},
	likesCount: 3,
	commentsCount: 2,
	repostsCount: 1,
	isLiked: false,
	isReposted: false,
	publishedAt: "2026-12-16T00:00:00Z",
	createdAt: "2026-12-16T00:00:00Z",
	updatedAt: "2026-12-16T00:00:00Z",
};

const POEM_UR: Poem = {
	id: "0194f2a8-1000-7d3e-8f4a-5b6c7d8e9f02",
	author: {
		id: "0194f2a8-2000-7d3e-8f4a-5b6c7d8e9f02",
		username: "faiz_ahmed",
		displayName: "Faiz Ahmed",
		avatarUrl: null,
		primaryLanguage: "ur",
		isFollowing: false,
	},
	title: "یادوں کا چراغ",
	content:
		"گلوں میں رنگ بھرے بادِ نو بہار چلے\nچلے بھی آؤ کہ گلشن کا کاروبار چلے",
	language: "ur",
	secondaryLanguages: [],
	hashtags: ["ghazal"],
	status: "published",
	prosodyResult: {
		language: "ur",
		meter: { system: "urdu-bahar" },
		rhymeScheme: "AA",
		lineCount: 2,
		stanzaCount: 1,
	},
	likesCount: 11,
	commentsCount: 4,
	repostsCount: 3,
	isLiked: false,
	isReposted: false,
	publishedAt: "2026-12-16T01:00:00Z",
	createdAt: "2026-12-16T01:00:00Z",
	updatedAt: "2026-12-16T01:00:00Z",
};

const WRITER_UR: WriterSummary = {
	id: "0194f2a8-3000-7d3e-8f4a-5b6c7d8e9f01",
	username: "parveen_s",
	displayName: "Parveen Shakir",
	avatarUrl: null,
	bio: "Khushboo in every couplet.",
	primaryLanguage: "ur",
	selectedLanguages: ["ur", "en"],
	poemsCount: 8,
	followersCount: 120,
	isFollowing: false,
};

function makeSession(overrides: Partial<PrivateUser> = {}): Session {
	return {
		accessToken: "jwt-discovery-test",
		expiresIn: 900,
		user: {
			id: "0194f2a8-9999-7d3e-8f4a-5b6c7d8e9f01",
			username: "reader_1",
			displayName: "Reader One",
			email: "reader@example.com",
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
			followersCount: 0,
			followingCount: 1,
			poemsCount: 0,
			createdAt: "2026-12-10T00:00:00Z",
			...overrides,
		},
	};
}

function jsonResponse(body: unknown, status = 200): Response {
	return new Response(JSON.stringify(body), {
		status,
		headers: { "Content-Type": "application/json" },
	});
}

function LocationSpy() {
	const location = useLocation();
	return (
		<output data-testid="location-spy">
			{`${location.pathname}${location.search}`}
		</output>
	);
}

function renderDiscoveryAt(
	initialPath: string,
	apiClient: ApiClient,
	session?: Session | null,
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
		defaultOptions: { queries: { retry: false } },
	});

	return render(
		<AppProviders
			queryClient={queryClient}
			apiClient={apiClient}
			initialSession={session ?? null}
			skipInitialRefresh
		>
			<MemoryRouter initialEntries={[initialPath]}>
				<LocationSpy />
				<AppRoutes />
			</MemoryRouter>
		</AppProviders>,
	);
}

describe("M1-6b Web Discovery (Home Feeds, Explore & Right Rail)", () => {
	beforeEach(() => {
		window.localStorage.clear();
	});

	afterEach(() => {
		cleanup();
		vi.restoreAllMocks();
	});

	it("renders guest Home For You banner, language filter pills, 6-line excerpt, hashtags, and cursor pagination", async () => {
		const requestedUrls: string[] = [];
		const fetchMock = vi
			.fn<typeof fetch>()
			.mockImplementation(async (input) => {
				const url = input instanceof Request ? input.url : String(input);
				requestedUrls.push(url);
				if (url.includes("/api/v1/languages")) {
					return jsonResponse({ data: SAMPLE_LANGUAGES });
				}
				if (url.includes("/api/v1/feeds/for-you")) {
					if (url.includes("language=ur")) {
						return jsonResponse({
							data: [POEM_UR],
							pagination: { hasMore: false },
						});
					}
					if (url.includes("cursor=page-2")) {
						return jsonResponse({
							data: [POEM_UR],
							pagination: { hasMore: false },
						});
					}
					return jsonResponse({
						data: [POEM_EN],
						pagination: { hasMore: true, nextCursor: "page-2" },
					});
				}
				if (url.includes("/api/v1/trending")) {
					const trending: Trending = {
						language: "en",
						windowHours: 24,
						computedAt: "2026-12-17T00:00:00Z",
						hashtags: [],
						poems: [],
					};
					return jsonResponse({ data: trending });
				}
				if (url.includes("/api/v1/discover/writers")) {
					return jsonResponse({ data: [], pagination: { hasMore: false } });
				}
				return jsonResponse({ data: [], pagination: { hasMore: false } });
			});

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});
		renderDiscoveryAt("/", client, null);

		const guestBanner = screen.getByLabelText("Join Qafia");
		expect(
			within(guestBanner).getByRole("link", { name: "Sign in" }),
		).toBeTruthy();
		expect(
			within(guestBanner).getByRole("link", { name: "Join" }),
		).toBeTruthy();
		expect(screen.queryByRole("tab", { name: "Following" })).toBeNull();

		expect(await screen.findByText("Morning Ink")).toBeTruthy();
		expect(screen.queryByText("Line seven")).toBeNull();
		expect(
			screen.getByRole("link", { name: "Read full poem" }).getAttribute("href"),
		).toBe(`/p/${POEM_EN.id}`);
		expect(
			screen.getByRole("link", { name: "#morning" }).getAttribute("href"),
		).toBe("/explore/en?hashtag=morning");

		fireEvent.click(screen.getByRole("button", { name: "Load more" }));
		expect(await screen.findByText("یادوں کا چراغ")).toBeTruthy();

		const langFieldset = screen.getByRole("group", {
			name: "Filter feed by language",
		});
		fireEvent.click(within(langFieldset).getByRole("button", { name: "اردو" }));
		await waitFor(() => {
			expect(
				requestedUrls.some((u) =>
					u.includes("/feeds/for-you?limit=20&language=ur"),
				),
			).toBe(true);
		});
	});

	it("renders Following tab for authenticated users with repost attribution and empty state CTA", async () => {
		const followingItem: FollowingFeedItem = {
			type: "repost",
			activityAt: "2026-12-17T08:00:00Z",
			repostedBy: {
				id: "0194f2a8-4444-7d3e-8f4a-5b6c7d8e9f04",
				username: "ghalib_fan",
				displayName: "Ghalib Fan",
				avatarUrl: null,
			},
			poem: POEM_UR,
		};

		let followingEmpty = false;
		const fetchMock = vi
			.fn<typeof fetch>()
			.mockImplementation(async (input) => {
				const url = input instanceof Request ? input.url : String(input);
				if (url.includes("/api/v1/languages")) {
					return jsonResponse({ data: SAMPLE_LANGUAGES });
				}
				if (url.includes("/api/v1/feeds/for-you")) {
					return jsonResponse({
						data: [POEM_EN],
						pagination: { hasMore: false },
					});
				}
				if (url.includes("/api/v1/feeds/following")) {
					return jsonResponse({
						data: followingEmpty ? [] : [followingItem],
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
		renderDiscoveryAt("/", client, makeSession());

		expect(screen.queryByLabelText("Join Qafia")).toBeNull();
		const followingTab = screen.getByRole("tab", { name: "Following" });
		fireEvent.click(followingTab);

		expect(await screen.findByText(/Reposted by/i)).toBeTruthy();
		expect(screen.getByRole("link", { name: "@ghalib_fan" })).toBeTruthy();
		expect(screen.getByText("یادوں کا چراغ")).toBeTruthy();

		cleanup();
		followingEmpty = true;
		renderDiscoveryAt("/", client, makeSession());
		fireEvent.click(screen.getByRole("tab", { name: "Following" }));
		expect(
			await screen.findByText("Your Following feed is quiet."),
		).toBeTruthy();
		expect(
			screen.getByRole("link", { name: "Discover poets" }).getAttribute("href"),
		).toBe("/explore");
	});

	it("supports /explore/ur RTL rendering, sort toggle, trending hashtag filter & clear, and invalid :lang recovery", async () => {
		const requestedUrls: string[] = [];
		const fetchMock = vi
			.fn<typeof fetch>()
			.mockImplementation(async (input) => {
				const url = input instanceof Request ? input.url : String(input);
				requestedUrls.push(url);
				if (url.includes("/api/v1/languages")) {
					return jsonResponse({ data: SAMPLE_LANGUAGES });
				}
				if (url.includes("/api/v1/trending")) {
					return jsonResponse({
						data: {
							language: "ur",
							windowHours: 24,
							computedAt: "2026-12-17T00:00:00Z",
							hashtags: [
								{
									normalizedTag: "ghazal",
									displayTag: "ghazal",
									poemCount: 7,
									engagementScore: 55,
								},
							],
							poems: [],
						},
					});
				}
				if (url.includes("/api/v1/discover/writers")) {
					return jsonResponse({
						data: [WRITER_UR],
						pagination: { hasMore: false },
					});
				}
				if (url.includes("/api/v1/explore")) {
					if (url.includes("hashtag=emptytag")) {
						return jsonResponse({
							data: [],
							pagination: { hasMore: false },
						});
					}
					return jsonResponse({
						data: [POEM_UR],
						pagination: { hasMore: false },
					});
				}
				return jsonResponse({ data: [], pagination: { hasMore: false } });
			});

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});
		renderDiscoveryAt("/explore/ur", client, makeSession());

		expect(screen.getByRole("heading", { name: "Explore Urdu" })).toBeTruthy();

		const poemTitle = await screen.findByText("یادوں کا چراغ");
		const heading = poemTitle.closest("h3");
		expect(heading?.getAttribute("lang")).toBe("ur");
		expect(heading?.getAttribute("dir")).toBe("rtl");
		expect(heading?.className).toContain("lang-ur");

		const main = screen.getByRole("main");
		expect(await within(main).findByText("Parveen Shakir")).toBeTruthy();

		fireEvent.click(within(main).getByRole("button", { name: "Recent" }));
		await waitFor(() => {
			expect(screen.getByTestId("location-spy").textContent).toContain(
				"sort=recent",
			);
			expect(requestedUrls.some((u) => u.includes("sort=recent"))).toBe(true);
		});

		const trendingSection = within(main).getByRole("region", {
			name: /24h Trending Hashtags/i,
		});
		fireEvent.click(
			within(trendingSection).getByRole("button", { name: /ghazal/i }),
		);
		await waitFor(() => {
			expect(screen.getByTestId("location-spy").textContent).toContain(
				"hashtag=ghazal",
			);
		});

		fireEvent.click(
			screen.getByRole("button", { name: "Clear hashtag filter" }),
		);
		await waitFor(() => {
			expect(screen.getByTestId("location-spy").textContent).not.toContain(
				"hashtag=",
			);
		});

		cleanup();
		renderDiscoveryAt("/explore/xx", client, null);
		const invalidAlert = screen.getByRole("alert");
		expect(invalidAlert.textContent).toContain(
			"Unsupported language community",
		);
		expect(
			within(invalidAlert).getByRole("link", { name: "All languages" }),
		).toBeTruthy();
		expect(
			within(invalidAlert).getByRole("link", { name: /اردو/ }),
		).toBeTruthy();
	});

	it("shows language-specific empty CTA on /explore/ur and handles right-rail Quick Search, Trending & Writers error/retry", async () => {
		let failRail = true;
		const fetchMock = vi
			.fn<typeof fetch>()
			.mockImplementation(async (input) => {
				const url = input instanceof Request ? input.url : String(input);
				if (url.includes("/api/v1/languages")) {
					return jsonResponse({ data: SAMPLE_LANGUAGES });
				}
				if (url.includes("/api/v1/explore")) {
					return jsonResponse({ data: [], pagination: { hasMore: false } });
				}
				if (url.includes("/api/v1/trending")) {
					if (failRail) {
						return jsonResponse(
							{
								error: {
									code: "SERVICE_UNAVAILABLE",
									message: "Trending cache offline.",
								},
							},
							503,
						);
					}
					return jsonResponse({
						data: {
							language: "ur",
							windowHours: 24,
							computedAt: "2026-12-17T00:00:00Z",
							hashtags: [
								{
									normalizedTag: "ishq",
									displayTag: "ishq",
									poemCount: 3,
									engagementScore: 19,
								},
							],
							poems: [],
						},
					});
				}
				if (url.includes("/api/v1/discover/writers")) {
					if (failRail) {
						return jsonResponse(
							{
								error: {
									code: "SERVICE_UNAVAILABLE",
									message: "Writers service unavailable.",
								},
							},
							503,
						);
					}
					return jsonResponse({
						data: [WRITER_UR],
						pagination: { hasMore: false },
					});
				}
				return jsonResponse({ data: [], pagination: { hasMore: false } });
			});

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});
		renderDiscoveryAt("/explore/ur", client, null);

		expect(
			await screen.findByText("No poems in Urdu yet — write the first one"),
		).toBeTruthy();

		const rightRail = screen.getByLabelText(
			"Reading preferences and legal links",
		);
		expect(
			await within(rightRail).findByText("Trending cache offline."),
		).toBeTruthy();
		expect(
			await within(rightRail).findByText("Writers service unavailable."),
		).toBeTruthy();

		failRail = false;
		const retryButtons = within(rightRail).getAllByRole("button", {
			name: "Retry",
		});
		for (const btn of retryButtons) {
			fireEvent.click(btn);
		}

		expect(await within(rightRail).findByText("#ishq")).toBeTruthy();
		expect(await within(rightRail).findByText("Parveen Shakir")).toBeTruthy();

		const quickInput = within(rightRail).getByRole("searchbox", {
			name: "Search poems and poets",
		});
		fireEvent.change(quickInput, { target: { value: "chandni" } });
		fireEvent.submit(quickInput.closest("form") as HTMLFormElement);

		await waitFor(() => {
			expect(screen.getByTestId("location-spy").textContent).toBe(
				"/search?q=chandni",
			);
		});
	});
});
