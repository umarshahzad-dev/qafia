import {
	type ApiClient,
	type BlockedUser,
	type CollectionDetail,
	type Comment,
	type Language,
	type Poem,
	type PrivateUser,
	type PublicProfile,
	type Session,
	type UserSummary,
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

const USER_A_ID = "0194f2a8-1b2c-7d3e-8f4a-5b6c7d8e9f01";
const USER_B_ID = "0194f2a8-2b2c-7d3e-8f4a-5b6c7d8e9f02";
const POEM_1_ID = "0194f2a8-1111-7d3e-8f4a-5b6c7d8e9f01";
const COLLECTION_1_ID = "0194f2a8-3333-7d3e-8f4a-5b6c7d8e9f03";

function makeUser(overrides: Partial<PrivateUser> = {}): PrivateUser {
	return {
		id: USER_B_ID,
		username: "poet_b",
		displayName: "Poet B",
		email: "poetb@example.com",
		emailVerified: true,
		role: "user",
		theme: "system",
		interfaceLanguage: "en",
		primaryLanguage: "en",
		selectedLanguages: ["en", "ur"],
		bio: "Reader and poet",
		location: "Lahore",
		influences: [],
		avatarUrl: null,
		coverUrl: null,
		followersCount: 2,
		followingCount: 3,
		poemsCount: 1,
		createdAt: "2026-12-10T00:00:00Z",
		...overrides,
	};
}

function makeSession(overrides: Partial<PrivateUser> = {}): Session {
	return {
		accessToken: "jwt-access-social",
		expiresIn: 900,
		user: makeUser(overrides),
	};
}

function makePublicProfile(
	overrides: Partial<PublicProfile> = {},
): PublicProfile {
	return {
		id: USER_A_ID,
		username: "poet_a",
		displayName: "Poet A",
		bio: "Ghazal writer",
		location: "Konya",
		influences: ["Rumi"],
		avatarUrl: null,
		coverUrl: null,
		primaryLanguage: "ur",
		selectedLanguages: ["ur", "en"],
		followersCount: 12,
		followingCount: 4,
		poemsCount: 2,
		isFollowing: false,
		createdAt: "2026-12-01T00:00:00Z",
		...overrides,
	};
}

function makePoem(overrides: Partial<Poem> = {}): Poem {
	return {
		id: POEM_1_ID,
		author: {
			id: USER_A_ID,
			username: "poet_a",
			displayName: "Poet A",
			avatarUrl: null,
			primaryLanguage: "ur",
			isFollowing: false,
		},
		title: "Evening Lanterns",
		content: "Lanterns sway beside the quiet gate\nThe river hums until late",
		language: "en",
		secondaryLanguages: [],
		hashtags: ["evening", "lanterns"],
		status: "published",
		prosodyResult: {
			language: "en",
			lineCount: 2,
			stanzaCount: 1,
			rhymeScheme: "AA",
			meter: { system: "syllabic", syllablesPerLine: [9, 7] },
		},
		likesCount: 4,
		commentsCount: 1,
		repostsCount: 1,
		isLiked: false,
		isReposted: false,
		publishedAt: "2026-12-15T10:00:00Z",
		createdAt: "2026-12-15T09:00:00Z",
		updatedAt: "2026-12-15T10:00:00Z",
		...overrides,
	};
}

function makeComment(overrides: Partial<Comment> = {}): Comment {
	return {
		id: "0194f2a8-c001-7d3e-8f4a-5b6c7d8e9f01",
		poemId: POEM_1_ID,
		author: {
			id: USER_B_ID,
			username: "poet_b",
			displayName: "Poet B",
			avatarUrl: null,
		},
		parentId: null,
		replyToUser: null as unknown as Comment["replyToUser"],
		content: "Beautiful cadence in the opening couplet.",
		isDeletedAuthor: false,
		likesCount: 2,
		repliesCount: 0,
		isLiked: false,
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
				requestId: "req-social-1",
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

function deferred<T>() {
	let resolve!: (value: T) => void;
	let reject!: (reason?: unknown) => void;
	const promise = new Promise<T>((res, rej) => {
		resolve = res;
		reject = rej;
	});
	return { promise, resolve, reject };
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

function renderAt(
	initialEntry: string,
	apiClient: ApiClient,
	initialSession: Session | null = null,
) {
	const queryClient = new QueryClient({
		defaultOptions: {
			queries: { retry: false },
			mutations: { retry: false },
		},
	});
	return render(
		<MemoryRouter initialEntries={[initialEntry]}>
			<AppProviders
				apiClient={apiClient}
				queryClient={queryClient}
				initialSession={initialSession}
				skipInitialRefresh
			>
				<AppRoutes />
				<LocationProbe />
			</AppProviders>
		</MemoryRouter>,
	);
}

describe("M1-5b Web Social Interactions, Comments & Safety UI", () => {
	beforeEach(() => {
		window.localStorage.clear();
		window.sessionStorage.clear();
	});

	afterEach(() => {
		cleanup();
		vi.restoreAllMocks();
	});

	it("optimistically toggles poem Like and Repost, reconciles across views, and rolls back on error", async () => {
		const poem = makePoem({ likesCount: 4, repostsCount: 1 });
		const pendingLike = deferred<Response>();
		let likeAttempts = 0;

		const fetchMock = vi.fn<typeof fetch>((input, init) => {
			const url = requestUrl(input);
			const method = requestMethod(input, init);
			if (url.endsWith("/api/v1/languages")) {
				return Promise.resolve(jsonResponse({ data: SAMPLE_LANGUAGES }));
			}
			if (url.endsWith(`/api/v1/poems/${poem.id}`) && method === "GET") {
				return Promise.resolve(jsonResponse({ data: poem }));
			}
			if (url.includes(`/api/v1/poems/${poem.id}/comments`)) {
				return Promise.resolve(
					jsonResponse({ data: [], pagination: { hasMore: false } }),
				);
			}
			if (url.endsWith(`/api/v1/poems/${poem.id}/like`) && method === "POST") {
				likeAttempts += 1;
				if (likeAttempts === 1) {
					return pendingLike.promise;
				}
				return Promise.resolve(
					errorResponse("SERVICE_UNAVAILABLE", "Like store unavailable.", 500),
				);
			}
			if (
				url.endsWith(`/api/v1/poems/${poem.id}/like`) &&
				method === "DELETE"
			) {
				return Promise.resolve(
					errorResponse(
						"SERVICE_UNAVAILABLE",
						"Unable to unlike right now.",
						500,
					),
				);
			}
			if (
				url.endsWith(`/api/v1/poems/${poem.id}/repost`) &&
				method === "POST"
			) {
				return Promise.resolve(
					jsonResponse({ data: { reposted: true, repostsCount: 2 } }),
				);
			}
			return Promise.resolve(errorResponse("NOT_FOUND", "Not found", 404));
		});

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});
		renderAt(`/p/${poem.id}`, client, makeSession());

		const likeButton = await screen.findByRole("button", { name: "Like poem" });
		const repostButton = screen.getByRole("button", { name: "Repost poem" });

		// Optimistic Like flip before server resolves
		fireEvent.click(likeButton);
		expect(likeButton.getAttribute("aria-pressed")).toBe("true");
		expect(likeButton.textContent).toContain("Liked");
		expect(likeButton.textContent).toContain("5");

		pendingLike.resolve(jsonResponse({ data: { liked: true, likesCount: 7 } }));
		await waitFor(() => {
			expect(
				screen.getByRole("button", { name: "Unlike poem" }).textContent,
			).toContain("7");
		});

		// Optimistic Repost success
		fireEvent.click(repostButton);
		await waitFor(() => {
			const updated = screen.getByRole("button", { name: "Remove repost" });
			expect(updated.getAttribute("aria-pressed")).toBe("true");
			expect(updated.textContent).toContain("2");
		});

		// Rollback on DELETE /like error
		const main = screen.getByRole("main");
		fireEvent.click(screen.getByRole("button", { name: "Unlike poem" }));
		await waitFor(() => {
			const alert = within(main).getByRole("alert");
			expect(alert.textContent).toContain("Unable to unlike right now.");
			const rolledBack = screen.getByRole("button", { name: "Unlike poem" });
			expect(rolledBack.getAttribute("aria-pressed")).toBe("true");
			expect(rolledBack.textContent).toContain("7");
		});
	});

	it("renders PoemEngagementBar on ProfilePoemsTab and CollectionPage and enforces guest/unverified gates", async () => {
		const poem = makePoem({
			isLiked: true,
			likesCount: 3,
			isReposted: false,
			repostsCount: 1,
		});
		const profile = makePublicProfile();
		const collectionDetail: CollectionDetail = {
			collection: {
				id: COLLECTION_1_ID,
				name: "Lantern Verses",
				description: "Curated verses",
				isPublic: true,
				poemsCount: 1,
				owner: {
					id: USER_A_ID,
					username: "poet_a",
					displayName: "Poet A",
					avatarUrl: null,
					primaryLanguage: "ur",
					isFollowing: false,
				},
				createdAt: "2026-12-12T00:00:00Z",
				updatedAt: "2026-12-12T00:00:00Z",
			},
			poems: [poem],
		};

		const fetchMock = vi.fn<typeof fetch>((input, init) => {
			const url = requestUrl(input);
			const method = requestMethod(input, init);
			if (url.endsWith("/api/v1/languages")) {
				return Promise.resolve(jsonResponse({ data: SAMPLE_LANGUAGES }));
			}
			if (url.endsWith("/api/v1/users/poet_a")) {
				return Promise.resolve(jsonResponse({ data: profile }));
			}
			if (url.includes("/api/v1/users/poet_a/poems")) {
				return Promise.resolve(
					jsonResponse({ data: [poem], pagination: { hasMore: false } }),
				);
			}
			if (url.includes(`/api/v1/collections/${COLLECTION_1_ID}`)) {
				return Promise.resolve(
					jsonResponse({
						data: collectionDetail,
						pagination: { hasMore: false },
					}),
				);
			}
			if (
				url.endsWith(`/api/v1/poems/${poem.id}/like`) &&
				method === "DELETE"
			) {
				return Promise.resolve(
					jsonResponse({ data: { liked: false, likesCount: 2 } }),
				);
			}
			return Promise.resolve(errorResponse("NOT_FOUND", "Not found", 404));
		});

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});

		// Guest on /u/poet_a clicks Like -> sees Sign in prompt
		renderAt("/u/poet_a", client, null);
		const guestLikeBtn = await screen.findByRole("button", {
			name: "Unlike poem",
		});
		fireEvent.click(guestLikeBtn);
		const main = screen.getByRole("main");
		const statusNotice = await within(main).findByRole("status");
		expect(statusNotice.textContent).toContain("Sign in");
		const loginLink = within(statusNotice).getByRole("link", {
			name: "Sign in",
		});
		expect(loginLink.getAttribute("href")).toBe("/login?next=%2Fu%2Fpoet_a");
		cleanup();

		// Unverified user on /collections/:collectionId: can DELETE existing like, blocked on POST repost
		renderAt(
			`/collections/${COLLECTION_1_ID}`,
			client,
			makeSession({ emailVerified: false }),
		);
		const unverifiedRepostBtn = await screen.findByRole("button", {
			name: "Repost poem",
		});
		fireEvent.click(unverifiedRepostBtn);
		const collectionMain = screen.getByRole("main");
		const verifyNotice = await within(collectionMain).findByRole("status");
		expect(verifyNotice.textContent).toContain("Verify your email address");

		const unverifiedUnlikeBtn = screen.getByRole("button", {
			name: "Unlike poem",
		});
		fireEvent.click(unverifiedUnlikeBtn);
		await waitFor(() => {
			const resetBtn = screen.getByRole("button", { name: "Like poem" });
			expect(resetBtn.getAttribute("aria-pressed")).toBe("false");
			expect(resetBtn.textContent).toContain("2");
		});
	});

	it("handles optimistic Follow with rollback and FollowListModal 4 states + pagination", async () => {
		let profile = makePublicProfile({ followersCount: 12, isFollowing: false });
		const pendingFollow = deferred<Response>();
		let followCalls = 0;
		let followersCalls = 0;

		const follower1: UserSummary = {
			id: "0194f2a8-f001-7d3e-8f4a-5b6c7d8e9f01",
			username: "follower_one",
			displayName: "Follower One",
			bio: "Loves Urdu poetry",
			avatarUrl: null,
			primaryLanguage: "ur",
			isFollowing: false,
		};
		const follower2: UserSummary = {
			id: "0194f2a8-f002-7d3e-8f4a-5b6c7d8e9f02",
			username: "follower_two",
			displayName: "Follower Two",
			bio: "",
			avatarUrl: null,
			primaryLanguage: "en",
			isFollowing: true,
		};

		const fetchMock = vi.fn<typeof fetch>((input, init) => {
			const url = requestUrl(input);
			const method = requestMethod(input, init);
			if (url.endsWith("/api/v1/languages")) {
				return Promise.resolve(jsonResponse({ data: SAMPLE_LANGUAGES }));
			}
			if (url.endsWith("/api/v1/users/poet_a") && method === "GET") {
				return Promise.resolve(jsonResponse({ data: profile }));
			}
			if (url.includes("/api/v1/users/poet_a/poems")) {
				return Promise.resolve(
					jsonResponse({ data: [], pagination: { hasMore: false } }),
				);
			}
			if (
				url.endsWith(`/api/v1/users/${USER_A_ID}/follow`) &&
				method === "POST"
			) {
				followCalls += 1;
				if (followCalls === 1) {
					return pendingFollow.promise;
				}
				return Promise.resolve(
					errorResponse("INTERNAL_ERROR", "Follow write failed.", 500),
				);
			}
			if (
				url.endsWith(`/api/v1/users/${USER_A_ID}/follow`) &&
				method === "DELETE"
			) {
				return Promise.resolve(
					errorResponse("INTERNAL_ERROR", "Unfollow failed right now.", 500),
				);
			}
			if (url.includes("/api/v1/users/poet_a/followers")) {
				followersCalls += 1;
				if (followersCalls === 1) {
					return Promise.resolve(
						errorResponse("SERVICE_UNAVAILABLE", "Followers unavailable.", 503),
					);
				}
				if (url.includes("cursor=cursor-2")) {
					return Promise.resolve(
						jsonResponse({
							data: [follower2],
							pagination: { hasMore: false },
						}),
					);
				}
				return Promise.resolve(
					jsonResponse({
						data: [follower1],
						pagination: { hasMore: true, nextCursor: "cursor-2" },
					}),
				);
			}
			if (url.includes("/api/v1/users/poet_a/following")) {
				return Promise.resolve(
					jsonResponse({ data: [], pagination: { hasMore: false } }),
				);
			}
			return Promise.resolve(errorResponse("NOT_FOUND", "Not found", 404));
		});

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});
		renderAt("/u/poet_a", client, makeSession());

		const followBtn = await screen.findByRole("button", {
			name: "Follow @poet_a",
		});
		fireEvent.click(followBtn);

		// Optimistic state immediately visible before server responds
		expect(followBtn.textContent).toBe("Following");
		expect(followBtn.getAttribute("aria-pressed")).toBe("true");
		await waitFor(() => {
			expect(screen.getByText("13")).toBeTruthy();
		});

		profile = { ...profile, isFollowing: true, followersCount: 13 };
		pendingFollow.resolve(
			jsonResponse({ data: { following: true, followersCount: 13 } }),
		);
		await waitFor(() => {
			expect(
				screen.getByRole("button", { name: "Unfollow @poet_a" }),
			).toBeTruthy();
		});

		// Rollback on unfollow error
		const main = screen.getByRole("main");
		fireEvent.click(screen.getByRole("button", { name: "Unfollow @poet_a" }));
		await waitFor(() => {
			expect(within(main).getByRole("alert").textContent).toContain(
				"Unfollow failed right now.",
			);
			expect(
				screen.getByRole("button", { name: "Unfollow @poet_a" }),
			).toBeTruthy();
			expect(screen.getByText("13")).toBeTruthy();
		});

		// Open Followers modal -> Error + Retry -> Populated + Load more
		fireEvent.click(screen.getByRole("button", { name: /13\s*Followers/i }));
		const dialog = await screen.findByRole("dialog");
		expect(
			await within(dialog).findByText("Followers unavailable."),
		).toBeTruthy();
		fireEvent.click(within(dialog).getByRole("button", { name: "Retry" }));
		expect(await within(dialog).findByText("Follower One")).toBeTruthy();

		fireEvent.click(within(dialog).getByRole("button", { name: "Load more" }));
		expect(await within(dialog).findByText("Follower Two")).toBeTruthy();

		fireEvent.click(
			within(dialog).getByRole("button", { name: "Close dialog" }),
		);
		await waitFor(() => {
			expect(screen.queryByRole("dialog")).toBeNull();
		});

		// Open Following modal -> Empty state
		fireEvent.click(screen.getByRole("button", { name: /4\s*Following/i }));
		const followingDialog = await screen.findByRole("dialog");
		expect(
			await within(followingDialog).findByText(
				"@poet_a is not following anyone yet.",
			),
		).toBeTruthy();
	});

	it("renders depth-2 comments (4 states, create, reply-to-reply flattening, like, edit, leaf delete, and anonymize)", async () => {
		const poem = makePoem({
			author: {
				id: USER_A_ID,
				username: "poet_a",
				displayName: "Poet A",
				avatarUrl: null,
				primaryLanguage: "ur",
				isFollowing: false,
			},
			commentsCount: 2,
		});

		const topCommentWithReplies = makeComment({
			id: "0194f2a8-c001-7d3e-8f4a-5b6c7d8e9f01",
			author: {
				id: USER_B_ID,
				username: "poet_b",
				displayName: "Poet B",
				avatarUrl: null,
			},
			content: "Opening stanza shines.",
			repliesCount: 1,
		});

		const leafCommentByA = makeComment({
			id: "0194f2a8-c002-7d3e-8f4a-5b6c7d8e9f02",
			author: {
				id: USER_A_ID,
				username: "poet_a",
				displayName: "Poet A",
				avatarUrl: null,
			},
			content: "Thank you for reading.",
			repliesCount: 0,
		});

		const depth2Reply = makeComment({
			id: "0194f2a8-r001-7d3e-8f4a-5b6c7d8e9f01",
			author: {
				id: USER_A_ID,
				username: "poet_a",
				displayName: "Poet A",
				avatarUrl: null,
			},
			parentId: topCommentWithReplies.id,
			replyToUser: {
				id: USER_B_ID,
				username: "poet_b",
				displayName: "Poet B",
				avatarUrl: null,
			},
			content: "Glad it resonated.",
			repliesCount: 0,
		});

		let commentFetchCalls = 0;
		const createdBodies: Array<Record<string, unknown>> = [];

		const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
			const url = requestUrl(input);
			const method = requestMethod(input, init);
			if (url.endsWith("/api/v1/languages")) {
				return jsonResponse({ data: SAMPLE_LANGUAGES });
			}
			if (url.endsWith(`/api/v1/poems/${poem.id}`) && method === "GET") {
				return jsonResponse({ data: poem });
			}
			if (
				url.includes(`/api/v1/poems/${poem.id}/comments`) &&
				method === "GET"
			) {
				commentFetchCalls += 1;
				if (commentFetchCalls === 1) {
					return errorResponse(
						"SERVICE_UNAVAILABLE",
						"Comments unavailable.",
						503,
					);
				}
				return jsonResponse({
					data: [topCommentWithReplies, leafCommentByA],
					pagination: { hasMore: false },
				});
			}
			if (
				url.includes(`/api/v1/poems/${poem.id}/comments`) &&
				method === "POST"
			) {
				const body = await readJsonBody(input, init);
				createdBodies.push(body);
				if (body.parentId === depth2Reply.id) {
					return jsonResponse(
						{
							data: makeComment({
								id: "0194f2a8-r002-7d3e-8f4a-5b6c7d8e9f02",
								author: {
									id: USER_B_ID,
									username: "poet_b",
									displayName: "Poet B",
									avatarUrl: null,
								},
								parentId: topCommentWithReplies.id,
								replyToUser: {
									id: USER_A_ID,
									username: "poet_a",
									displayName: "Poet A",
									avatarUrl: null,
								},
								content: String(body.content),
							}),
						},
						201,
					);
				}
				return jsonResponse(
					{
						data: makeComment({
							id: "0194f2a8-c003-7d3e-8f4a-5b6c7d8e9f03",
							content: String(body.content),
						}),
					},
					201,
				);
			}
			if (
				url.includes(`/api/v1/comments/${topCommentWithReplies.id}/replies`) &&
				method === "GET"
			) {
				return jsonResponse({
					data: [depth2Reply],
					pagination: { hasMore: false },
				});
			}
			if (
				url.endsWith(`/api/v1/comments/${topCommentWithReplies.id}`) &&
				method === "PATCH"
			) {
				const body = await readJsonBody(input, init);
				return jsonResponse({
					data: {
						...topCommentWithReplies,
						content: String(body.content),
						updatedAt: "2026-12-16T11:30:00Z",
					},
				});
			}
			if (
				url.endsWith(`/api/v1/comments/${topCommentWithReplies.id}/like`) &&
				method === "POST"
			) {
				return jsonResponse({ data: { liked: true, likesCount: 3 } });
			}
			if (
				url.endsWith(`/api/v1/comments/${topCommentWithReplies.id}`) &&
				method === "DELETE"
			) {
				return new Response(null, { status: 204 });
			}
			if (
				url.endsWith("/api/v1/comments/0194f2a8-c003-7d3e-8f4a-5b6c7d8e9f03") &&
				method === "DELETE"
			) {
				return new Response(null, { status: 204 });
			}
			return errorResponse("NOT_FOUND", "Not found", 404);
		});

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});
		renderAt(`/p/${poem.id}`, client, makeSession());

		// Error + Retry for comments list
		expect(await screen.findByText("Comments unavailable.")).toBeTruthy();
		const commentsSection = document.getElementById("comments") as HTMLElement;
		fireEvent.click(
			within(commentsSection).getByRole("button", { name: "Retry" }),
		);
		expect(
			await within(commentsSection).findByText("Opening stanza shines."),
		).toBeTruthy();

		// Create top-level comment (bidi-plaintext + char counter)
		const composer = within(commentsSection).getByLabelText("Add a response");
		expect(composer.className).toContain("bidi-plaintext");
		fireEvent.change(composer, {
			target: { value: "Mixed فارسی and English line" },
		});
		expect(within(commentsSection).getByText("28/1000")).toBeTruthy();
		fireEvent.click(
			within(commentsSection).getByRole("button", { name: "Post comment" }),
		);
		expect(
			await within(commentsSection).findByText("Mixed فارسی and English line"),
		).toBeTruthy();

		// Delete newly created leaf comment -> removes from list
		const leafCard = within(commentsSection)
			.getByText("Mixed فارسی and English line")
			.closest("article") as HTMLElement;
		fireEvent.click(within(leafCard).getByRole("button", { name: "Delete" }));
		fireEvent.click(
			within(leafCard).getByRole("button", { name: "Confirm delete" }),
		);
		await waitFor(() => {
			expect(
				within(commentsSection).queryByText("Mixed فارسی and English line"),
			).toBeNull();
		});

		// Optimistic Like on top comment
		const topCard = within(commentsSection)
			.getByText("Opening stanza shines.")
			.closest("article") as HTMLElement;
		fireEvent.click(
			within(topCard).getByRole("button", { name: "Like comment" }),
		);
		await waitFor(() => {
			const likedBtn = within(topCard).getByRole("button", {
				name: "Unlike comment",
			});
			expect(likedBtn.getAttribute("aria-pressed")).toBe("true");
			expect(likedBtn.textContent).toContain("3");
		});

		// Inline Edit -> shows (edited)
		fireEvent.click(within(topCard).getByRole("button", { name: "Edit" }));
		const editBox = within(topCard).getByLabelText("Edit comment");
		fireEvent.change(editBox, {
			target: { value: "Opening stanza shines brightly." },
		});
		fireEvent.click(within(topCard).getByRole("button", { name: "Save" }));
		expect(
			await within(topCard).findByText("Opening stanza shines brightly.", {
				selector: "p",
			}),
		).toBeTruthy();
		expect(within(topCard).getByText(/\(edited\)/)).toBeTruthy();

		// Expand depth-2 replies and reply to a depth-2 reply
		fireEvent.click(
			within(topCard).getByRole("button", { name: /View 1 reply/i }),
		);
		expect(await within(topCard).findByText("Glad it resonated.")).toBeTruthy();

		const replyCard = within(topCard)
			.getByText("Glad it resonated.")
			.closest("article") as HTMLElement;
		fireEvent.click(within(replyCard).getByRole("button", { name: "Reply" }));
		const replyInput = within(replyCard).getByLabelText("Replying to @poet_a");
		fireEvent.change(replyInput, {
			target: { value: "Looking forward to your next ghazal." },
		});
		fireEvent.click(
			within(replyCard).getByRole("button", { name: "Post reply" }),
		);
		expect(
			await within(topCard).findByText("Looking forward to your next ghazal."),
		).toBeTruthy();
		expect(createdBodies.some((b) => b.parentId === depth2Reply.id)).toBe(true);

		// Delete top-level comment that has replies -> anonymizes in place to Deleted Poet / [deleted]
		const deleteTopBtn = within(topCard).getAllByRole("button", {
			name: "Delete",
		})[0];
		expect(deleteTopBtn).toBeTruthy();
		if (deleteTopBtn) {
			fireEvent.click(deleteTopBtn);
		}
		fireEvent.click(
			within(topCard).getByRole("button", { name: "Confirm delete" }),
		);
		expect(await within(topCard).findByText("Deleted Poet")).toBeTruthy();
		expect(within(topCard).getByText("[deleted]")).toBeTruthy();
		expect(
			within(topCard).queryByRole("button", { name: "Unlike comment" }),
		).toBeNull();
		expect(
			within(topCard).getAllByRole("button", { name: "Like comment" }),
		).toHaveLength(2);
		expect(
			within(topCard).getByRole("button", {
				name: /Hide replies|View 2 replies/i,
			}),
		).toBeTruthy();
	});

	it("renders empty comments state when poem has zero comments", async () => {
		const poem = makePoem({ commentsCount: 0 });
		const fetchMock = vi.fn<typeof fetch>((input) => {
			const url = requestUrl(input);
			if (url.endsWith("/api/v1/languages")) {
				return Promise.resolve(jsonResponse({ data: SAMPLE_LANGUAGES }));
			}
			if (url.endsWith(`/api/v1/poems/${poem.id}`)) {
				return Promise.resolve(jsonResponse({ data: poem }));
			}
			if (url.includes(`/api/v1/poems/${poem.id}/comments`)) {
				return Promise.resolve(
					jsonResponse({ data: [], pagination: { hasMore: false } }),
				);
			}
			return Promise.resolve(errorResponse("NOT_FOUND", "Not found", 404));
		});

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});
		renderAt(`/p/${poem.id}`, client, makeSession());

		expect(
			await screen.findByText("No comments yet — share the first response."),
		).toBeTruthy();
	});

	it("executes ReportModal validation + 201 submission and BlockUserModal flow with post-block confirmation", async () => {
		const profile = makePublicProfile();
		let blocked = false;
		const reportBodies: Array<Record<string, unknown>> = [];

		const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
			const url = requestUrl(input);
			const method = requestMethod(input, init);
			if (url.endsWith("/api/v1/languages")) {
				return jsonResponse({ data: SAMPLE_LANGUAGES });
			}
			if (url.endsWith("/api/v1/users/poet_a")) {
				if (blocked) {
					return errorResponse("NOT_FOUND", "User not found.", 404);
				}
				return jsonResponse({ data: profile });
			}
			if (url.includes("/api/v1/users/poet_a/poems")) {
				return jsonResponse({ data: [], pagination: { hasMore: false } });
			}
			if (url.endsWith("/api/v1/reports") && method === "POST") {
				const body = await readJsonBody(input, init);
				reportBodies.push(body);
				return jsonResponse(
					{
						data: {
							id: "0194f2a8-9999-7d3e-8f4a-5b6c7d8e9f01",
							targetType: body.targetType,
							targetId: body.targetId,
							reason: body.reason,
							details: body.details ?? "",
							status: "open",
							createdAt: "2026-12-16T12:00:00Z",
						},
					},
					201,
				);
			}
			if (
				url.endsWith(`/api/v1/users/${USER_A_ID}/block`) &&
				method === "POST"
			) {
				blocked = true;
				return jsonResponse({ data: { blocked: true } });
			}
			return errorResponse("NOT_FOUND", "Not found", 404);
		});

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});
		renderAt("/u/poet_a", client, makeSession());

		// Report user modal
		fireEvent.click(await screen.findByRole("button", { name: "Report" }));
		const reportDialog = await screen.findByRole("dialog");
		fireEvent.click(
			within(reportDialog).getByRole("button", { name: "Submit report" }),
		);
		expect(
			within(reportDialog).getByText("Select a reason for this report."),
		).toBeTruthy();

		fireEvent.change(within(reportDialog).getByLabelText("Reason"), {
			target: { value: "harassment" },
		});
		fireEvent.change(
			within(reportDialog).getByLabelText("Additional details (optional)"),
			{ target: { value: "Repeated unwanted replies." } },
		);
		expect(within(reportDialog).getByText("26/500")).toBeTruthy();
		fireEvent.click(
			within(reportDialog).getByRole("button", { name: "Submit report" }),
		);
		expect(
			await within(reportDialog).findByText(
				/Your report has been submitted for moderation review/i,
			),
		).toBeTruthy();
		expect(reportBodies[0]).toEqual({
			targetType: "user",
			targetId: USER_A_ID,
			reason: "harassment",
			details: "Repeated unwanted replies.",
		});
		fireEvent.click(within(reportDialog).getByRole("button", { name: "Done" }));

		// Block user modal -> Escape closes -> reopen and confirm
		fireEvent.click(screen.getByRole("button", { name: "Block" }));
		expect(await screen.findByRole("dialog")).toBeTruthy();
		fireEvent.keyDown(window, { key: "Escape" });
		await waitFor(() => {
			expect(screen.queryByRole("dialog")).toBeNull();
		});

		fireEvent.click(screen.getByRole("button", { name: "Block" }));
		const blockDialog = await screen.findByRole("dialog");
		fireEvent.click(
			within(blockDialog).getByRole("button", { name: "Block @poet_a" }),
		);

		expect(
			await screen.findByRole("heading", { name: "Account blocked" }),
		).toBeTruthy();
		expect(
			screen
				.getByRole("link", { name: "Manage Blocked Users" })
				.getAttribute("href"),
		).toBe("/settings?tab=blocked");
		expect(
			screen.getByRole("link", { name: "Back to Home" }).getAttribute("href"),
		).toBe("/");
	});

	it("renders /settings?tab=blocked with 4 states, pagination, and Unblock action", async () => {
		let blocksFetchCalls = 0;
		const blockedUser1: BlockedUser = {
			id: USER_A_ID,
			username: "poet_a",
			displayName: "Poet A",
			avatarUrl: null,
			blockedAt: "2026-12-16T08:00:00Z",
		};
		const blockedUser2: BlockedUser = {
			id: "0194f2a8-b002-7d3e-8f4a-5b6c7d8e9f02",
			username: "spam_bot",
			displayName: "Spam Bot",
			avatarUrl: null,
			blockedAt: "2026-12-15T08:00:00Z",
		};
		let activeBlocked = [blockedUser1, blockedUser2];

		const fetchMock = vi.fn<typeof fetch>((input, init) => {
			const url = requestUrl(input);
			const method = requestMethod(input, init);
			if (url.endsWith("/api/v1/languages")) {
				return Promise.resolve(jsonResponse({ data: SAMPLE_LANGUAGES }));
			}
			if (url.includes("/api/v1/users/me/blocks") && method === "GET") {
				blocksFetchCalls += 1;
				if (blocksFetchCalls === 1) {
					return Promise.resolve(
						errorResponse("SERVICE_UNAVAILABLE", "Blocks unavailable.", 503),
					);
				}
				if (url.includes("cursor=page-2")) {
					return Promise.resolve(
						jsonResponse({
							data: activeBlocked.filter((u) => u.id === blockedUser2.id),
							pagination: { hasMore: false },
						}),
					);
				}
				return Promise.resolve(
					jsonResponse({
						data: activeBlocked.filter((u) => u.id === blockedUser1.id),
						pagination: {
							hasMore: activeBlocked.some((u) => u.id === blockedUser2.id),
							...(activeBlocked.some((u) => u.id === blockedUser2.id)
								? { nextCursor: "page-2" }
								: {}),
						},
					}),
				);
			}
			if (
				url.endsWith(`/api/v1/users/${USER_A_ID}/block`) &&
				method === "DELETE"
			) {
				activeBlocked = activeBlocked.filter((u) => u.id !== USER_A_ID);
				return Promise.resolve(jsonResponse({ data: { blocked: false } }));
			}
			if (
				url.endsWith(`/api/v1/users/${blockedUser2.id}/block`) &&
				method === "DELETE"
			) {
				activeBlocked = activeBlocked.filter((u) => u.id !== blockedUser2.id);
				return Promise.resolve(jsonResponse({ data: { blocked: false } }));
			}
			return Promise.resolve(errorResponse("NOT_FOUND", "Not found", 404));
		});

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});
		renderAt("/settings?tab=blocked", client, makeSession());

		expect(await screen.findByText("Blocks unavailable.")).toBeTruthy();
		const main = screen.getByRole("main");
		fireEvent.click(within(main).getByRole("button", { name: "Retry" }));

		expect(await screen.findByText("Poet A")).toBeTruthy();
		fireEvent.click(screen.getByRole("button", { name: "Load more" }));
		expect(await screen.findByText("Spam Bot")).toBeTruthy();

		// Unblock both -> transitions to empty state
		const firstRow = screen.getByText("Poet A").closest("li") as HTMLElement;
		fireEvent.click(within(firstRow).getByRole("button", { name: "Unblock" }));
		expect(await screen.findByText("Unblocked @poet_a.")).toBeTruthy();
		expect(screen.queryByText("Poet A")).toBeNull();

		const secondRow = screen.getByText("Spam Bot").closest("li") as HTMLElement;
		fireEvent.click(within(secondRow).getByRole("button", { name: "Unblock" }));
		expect(
			await screen.findByText("You haven't blocked any accounts."),
		).toBeTruthy();
	});
});
