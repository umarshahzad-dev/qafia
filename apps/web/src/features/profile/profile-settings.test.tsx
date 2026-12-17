import {
	type ApiClient,
	type Language,
	type PrivateUser,
	type PublicProfile,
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
import { MemoryRouter, Route, Routes, useLocation } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AppRoutes } from "../../App";
import { RequireAuth } from "../../app/auth";
import { AppProviders, THEME_STORAGE_KEY } from "../../app/providers";
import { AppShell } from "../../app/shell";
import { SettingsPage } from "../settings/SettingsPage";

const SAMPLE_LANGUAGES: Language[] = [
	{ code: "en", name: "English", nativeName: "English", direction: "ltr" },
	{ code: "ur", name: "Urdu", nativeName: "اردو", direction: "rtl" },
	{ code: "tr", name: "Turkish", nativeName: "Türkçe", direction: "ltr" },
];

function makeUser(overrides: Partial<PrivateUser> = {}): PrivateUser {
	return {
		id: "0194f2a8-1b2c-7d3e-8f4a-5b6c7d8e9f01",
		username: "mir_taqi",
		displayName: "Mir Taqi",
		email: "poet@example.com",
		emailVerified: false,
		role: "user",
		theme: "system",
		interfaceLanguage: "en",
		primaryLanguage: "en",
		selectedLanguages: ["en", "ur"],
		bio: "Classical ghazal poet",
		location: "Delhi",
		influences: ["Saadi", "Hafiz"],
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
		id: "0194f2a8-1b2c-7d3e-8f4a-5b6c7d8e9f01",
		username: "mir_taqi",
		displayName: "Mir Taqi",
		bio: "Line one\nاردو شعر",
		location: "Delhi",
		influences: ["Saadi", "Hafiz"],
		avatarUrl: null,
		coverUrl: null,
		primaryLanguage: "ur",
		selectedLanguages: ["en", "ur"],
		followersCount: 12,
		followingCount: 5,
		poemsCount: 3,
		isFollowing: false,
		createdAt: "2026-06-15T00:00:00Z",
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

function mockMatchMedia(prefersDark = false) {
	Object.defineProperty(window, "matchMedia", {
		writable: true,
		configurable: true,
		value: vi.fn().mockImplementation((query: string) => ({
			matches: query === "(prefers-color-scheme: dark)" ? prefersDark : false,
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

function requestHeaders(input: RequestInfo | URL, init?: RequestInit): Headers {
	return new Headers(
		init?.headers ?? (input instanceof Request ? input.headers : undefined),
	);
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
	options: {
		initialSession?: Session | null;
		skipInitialRefresh?: boolean;
		prefersDark?: boolean;
		googleClientId?: string;
		onMockDeleteGoogleCredential?: (trigger: (idToken: string) => void) => void;
	} = {},
) {
	mockMatchMedia(options.prefersDark ?? false);
	const queryClient = new QueryClient({
		defaultOptions: {
			queries: {
				retry: false,
			},
		},
	});
	return render(
		<AppProviders
			queryClient={queryClient}
			apiClient={apiClient}
			initialSession={options.initialSession}
			skipInitialRefresh={options.skipInitialRefresh ?? true}
		>
			<MemoryRouter initialEntries={[initialPath]}>
				<LocationProbe />
				{options.googleClientId || options.onMockDeleteGoogleCredential ? (
					<Routes>
						<Route element={<AppShell />}>
							<Route path="/" element={<div>Home Stub</div>} />
							<Route
								path="/settings"
								element={
									<RequireAuth>
										<SettingsPage
											googleClientId={options.googleClientId}
											onMockDeleteGoogleCredential={
												options.onMockDeleteGoogleCredential
											}
										/>
									</RequireAuth>
								}
							/>
						</Route>
					</Routes>
				) : (
					<AppRoutes />
				)}
			</MemoryRouter>
		</AppProviders>,
	);
}

describe("Public Profile (/u/:username)", () => {
	beforeEach(() => {
		window.localStorage.clear();
		delete document.documentElement.dataset.theme;
	});

	afterEach(() => {
		cleanup();
		vi.restoreAllMocks();
	});

	it("renders loading skeleton with aria-busy=true", () => {
		const fetchMock = vi.fn<typeof fetch>((input) => {
			const url = requestUrl(input);
			if (url.endsWith("/api/v1/languages")) {
				return Promise.resolve(jsonResponse({ data: SAMPLE_LANGUAGES }));
			}
			return new Promise<Response>(() => {});
		});
		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});

		renderWithRouter("/u/mir_taqi", client);
		const loading = screen.getByLabelText("Loading poet profile");
		expect(loading.getAttribute("aria-busy")).toBe("true");
	});

	it("renders populated profile with RTL bio, language badges, tabs, and owner Edit profile link without leaking email", async () => {
		const profile = makePublicProfile({
			coverUrl: "http://localhost:9000/qafia-media/covers/c1.webp",
			avatarUrl: "http://localhost:9000/qafia-media/avatars/a1.png",
		});

		const fetchMock = vi.fn<typeof fetch>((input) => {
			const url = requestUrl(input);
			if (url.endsWith("/api/v1/languages")) {
				return Promise.resolve(jsonResponse({ data: SAMPLE_LANGUAGES }));
			}
			if (url.endsWith("/api/v1/users/mir_taqi")) {
				return Promise.resolve(jsonResponse({ data: profile }));
			}
			if (url.includes("/api/v1/users/mir_taqi/poems")) {
				return Promise.resolve(
					jsonResponse({ data: [], pagination: { hasMore: false } }),
				);
			}
			if (url.includes("/api/v1/users/mir_taqi/collections")) {
				return Promise.resolve(
					jsonResponse({ data: [], pagination: { hasMore: false } }),
				);
			}
			return Promise.resolve(errorResponse("NOT_FOUND", "Not found", 404));
		});
		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});

		renderWithRouter("/u/mir_taqi", client, {
			initialSession: makeSession({
				emailVerified: true,
				email: "private-owner@example.com",
			}),
		});

		const main = screen.getByRole("main");
		expect(
			await within(main).findByRole("heading", { name: "Mir Taqi" }),
		).toBeTruthy();
		expect(within(main).getByText("@mir_taqi")).toBeTruthy();
		expect(within(main).getByAltText("Mir Taqi cover")).toBeTruthy();
		expect(within(main).getByAltText("Mir Taqi avatar")).toBeTruthy();

		const bio = within(main).getByText(/Line one/);
		expect(bio.className).toContain("bidi-plaintext");
		expect(bio.className).toContain("whitespace-pre-wrap");

		expect(within(main).getByText("Delhi")).toBeTruthy();
		expect(within(main).getByText(/Joined June 2026/)).toBeTruthy();
		expect(within(main).getByText("Saadi")).toBeTruthy();
		expect(within(main).getByText("Hafiz")).toBeTruthy();

		const urBadge = within(main).getByText("Urdu (اردو)");
		expect(urBadge.getAttribute("lang")).toBe("ur");
		expect(urBadge.getAttribute("dir")).toBe("rtl");
		expect(within(main).getByText("Primary")).toBeTruthy();

		expect(
			within(main)
				.getByRole("link", { name: "Edit profile" })
				.getAttribute("href"),
		).toBe("/settings");
		expect(main.textContent).not.toContain("private-owner@example.com");

		expect(within(main).queryByRole("tab", { name: "Likes" })).toBeNull();
		expect(
			await within(main).findByText("No published poems yet."),
		).toBeTruthy();
		expect(
			within(main)
				.getByRole("link", { name: "Write a poem" })
				.getAttribute("href"),
		).toBe("/write");
		fireEvent.click(within(main).getByRole("tab", { name: "Collections" }));
		expect(
			await within(main).findByText("No chapbooks or collections yet."),
		).toBeTruthy();
	});

	it("renders initials fallback and hides Edit profile for non-owner visitors", async () => {
		const profile = makePublicProfile({
			avatarUrl: null,
			coverUrl: null,
		});
		const fetchMock = vi.fn<typeof fetch>((input) => {
			const url = requestUrl(input);
			if (url.endsWith("/api/v1/languages")) {
				return Promise.resolve(jsonResponse({ data: SAMPLE_LANGUAGES }));
			}
			return Promise.resolve(jsonResponse({ data: profile }));
		});
		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});

		renderWithRouter("/u/mir_taqi", client, {
			initialSession: null,
		});

		const main = screen.getByRole("main");
		expect(
			await within(main).findByRole("heading", { name: "Mir Taqi" }),
		).toBeTruthy();
		expect(within(main).getByText("MT")).toBeTruthy();
		expect(
			within(main).queryByRole("link", { name: "Edit profile" }),
		).toBeNull();
		expect(
			within(main).getByRole("button", { name: "Follow @mir_taqi" }),
		).toBeTruthy();
		expect(within(main).getByRole("button", { name: "Block" })).toBeTruthy();
		expect(within(main).getByRole("button", { name: "Report" })).toBeTruthy();
	});

	it("renders 404 Poet not found state and Back to Home link", async () => {
		const fetchMock = vi.fn<typeof fetch>((input) => {
			const url = requestUrl(input);
			if (url.endsWith("/api/v1/languages")) {
				return Promise.resolve(jsonResponse({ data: SAMPLE_LANGUAGES }));
			}
			return Promise.resolve(
				errorResponse("NOT_FOUND", "User not found.", 404),
			);
		});
		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});

		renderWithRouter("/u/nobody_here", client);
		const main = screen.getByRole("main");
		expect(
			await within(main).findByRole("heading", { name: "Poet not found" }),
		).toBeTruthy();
		expect(
			within(main)
				.getByRole("link", { name: "Back to Home" })
				.getAttribute("href"),
		).toBe("/");
		expect(within(main).queryByRole("alert")).toBeNull();
	});

	it("renders safe error state on 503 and recovers on Retry", async () => {
		let attempts = 0;
		const fetchMock = vi.fn<typeof fetch>((input) => {
			const url = requestUrl(input);
			if (url.endsWith("/api/v1/languages")) {
				return Promise.resolve(jsonResponse({ data: SAMPLE_LANGUAGES }));
			}
			attempts += 1;
			if (attempts === 1) {
				return Promise.resolve(
					errorResponse("SERVICE_UNAVAILABLE", "Database unavailable.", 503),
				);
			}
			return Promise.resolve(jsonResponse({ data: makePublicProfile() }));
		});
		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});

		renderWithRouter("/u/mir_taqi", client);
		const main = screen.getByRole("main");
		const alert = await within(main).findByRole("alert");
		expect(alert.textContent).toContain("Database unavailable.");
		expect(alert.textContent).not.toContain("SERVICE_UNAVAILABLE");

		fireEvent.click(within(main).getByRole("button", { name: "Retry" }));
		expect(
			await within(main).findByRole("heading", { name: "Mir Taqi" }),
		).toBeTruthy();
	});
});

describe("Settings (/settings)", () => {
	beforeEach(() => {
		window.localStorage.clear();
		delete document.documentElement.dataset.theme;
	});

	afterEach(() => {
		cleanup();
		vi.restoreAllMocks();
	});

	it("redirects unauthenticated user to /login?next=%2Fsettings and shows skeleton while loading", async () => {
		const pendingClient = createApiClient("http://localhost:8080/api/v1", {
			fetch: vi.fn<typeof fetch>(() => new Promise<Response>(() => {})),
		});

		renderWithRouter("/settings", pendingClient, {
			skipInitialRefresh: false,
		});
		const pendingMain = screen.getByRole("main");
		expect(
			within(pendingMain)
				.getByLabelText("Checking session")
				.getAttribute("aria-busy"),
		).toBe("true");
		expect(screen.getByTestId("location-probe").textContent).toBe("/settings");

		cleanup();

		const guestClient = createApiClient("http://localhost:8080/api/v1", {
			fetch: vi
				.fn<typeof fetch>()
				.mockResolvedValue(jsonResponse({ data: SAMPLE_LANGUAGES })),
		});
		renderWithRouter("/settings", guestClient, {
			initialSession: null,
		});
		await waitFor(() => {
			expect(screen.getByTestId("location-probe").textContent).toBe(
				"/login?next=%2Fsettings",
			);
		});
	});

	it("switches settings tabs and syncs ?tab= query parameter", async () => {
		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: vi
				.fn<typeof fetch>()
				.mockResolvedValue(jsonResponse({ data: SAMPLE_LANGUAGES })),
		});

		renderWithRouter("/settings?tab=unknown", client, {
			initialSession: makeSession(),
		});

		expect(
			screen
				.getByRole("tab", { name: "Profile & Media" })
				.getAttribute("aria-selected"),
		).toBe("true");

		fireEvent.click(screen.getByRole("tab", { name: "Languages" }));
		expect(screen.getByTestId("location-probe").textContent).toBe(
			"/settings?tab=languages",
		);
		expect(screen.getByText(/English \(MVP\)/)).toBeTruthy();

		fireEvent.click(screen.getByRole("tab", { name: "Account & Security" }));
		expect(screen.getByTestId("location-probe").textContent).toBe(
			"/settings?tab=security",
		);
		expect(screen.getByText("Change Password")).toBeTruthy();

		fireEvent.click(screen.getByRole("tab", { name: "Appearance" }));
		expect(screen.getByTestId("location-probe").textContent).toBe(
			"/settings?tab=appearance",
		);
		expect(
			within(screen.getByRole("main")).getByRole("heading", {
				name: "Appearance",
			}),
		).toBeTruthy();
	});

	it("saves profile details, validates bio/influences, and updates username with 409 conflict handling", async () => {
		const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
			const url = requestUrl(input);
			const method = requestMethod(input, init);
			if (url.endsWith("/api/v1/languages")) {
				return jsonResponse({ data: SAMPLE_LANGUAGES });
			}
			if (url.endsWith("/api/v1/users/me") && method === "PATCH") {
				const body = await readJsonBody(input, init);
				return jsonResponse({
					data: makeUser({
						displayName: String(body.displayName ?? "Mir Taqi"),
						bio: String(body.bio ?? ""),
						location: String(body.location ?? ""),
						influences: (body.influences as string[]) ?? [],
					}),
				});
			}
			if (url.endsWith("/api/v1/users/me/username") && method === "PATCH") {
				const body = await readJsonBody(input, init);
				if (body.username === "taken_handle") {
					return errorResponse(
						"USERNAME_TAKEN",
						"That username is already taken.",
						409,
					);
				}
				return jsonResponse({
					data: makeUser({ username: String(body.username) }),
				});
			}
			return errorResponse("NOT_FOUND", "Not found", 404);
		});
		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});

		renderWithRouter("/settings", client, {
			initialSession: makeSession({
				displayName: "Mir Taqi",
				bio: "Old bio",
				location: "Delhi",
				influences: ["Saadi"],
			}),
		});

		const bioInput = screen.getByLabelText("Bio");
		fireEvent.change(bioInput, { target: { value: "a".repeat(301) } });
		expect(screen.getByText("301/300")).toBeTruthy();
		fireEvent.click(screen.getByRole("button", { name: "Save profile" }));
		expect(
			await screen.findByText("Bio must be 300 characters or fewer."),
		).toBeTruthy();

		fireEvent.change(screen.getByLabelText("Display name"), {
			target: { value: "Mir Taqi Mir" },
		});
		fireEvent.change(bioInput, { target: { value: "New ghazal bio" } });
		fireEvent.change(screen.getByLabelText("Location"), {
			target: { value: "Lucknow" },
		});
		fireEvent.change(screen.getByLabelText(/Literary influences/), {
			target: { value: "Ghalib" },
		});
		fireEvent.click(screen.getByRole("button", { name: "Add" }));
		fireEvent.click(screen.getByRole("button", { name: "Save profile" }));

		expect(await screen.findByText("Profile details saved.")).toBeTruthy();
		expect(screen.getAllByText("Mir Taqi Mir").length).toBeGreaterThan(0);

		const usernameInput = screen.getByLabelText("Username");
		const updateUsernameBtn = screen.getByRole("button", {
			name: "Update username",
		}) as HTMLButtonElement;
		expect(updateUsernameBtn.disabled).toBe(true);

		fireEvent.change(usernameInput, { target: { value: "taken_handle" } });
		expect(updateUsernameBtn.disabled).toBe(false);
		fireEvent.click(updateUsernameBtn);
		expect(
			await screen.findAllByText("That username is already taken."),
		).toBeTruthy();

		fireEvent.change(usernameInput, { target: { value: "mir_lucknow" } });
		fireEvent.click(updateUsernameBtn);
		expect(
			await screen.findByText("Username updated to @mir_lucknow."),
		).toBeTruthy();
		expect(screen.getAllByText("@mir_lucknow").length).toBeGreaterThan(0);
	});

	it("validates media MIME/size client-side and executes presign -> S3 PUT (no Auth header) -> confirm", async () => {
		const s3FetchSpy = vi.fn<typeof fetch>(async (input, init) => {
			const url = requestUrl(input);
			if (url.startsWith("http://localhost:9000/")) {
				return new Response(null, { status: 200 });
			}
			if (url.endsWith("/api/v1/languages")) {
				return jsonResponse({ data: SAMPLE_LANGUAGES });
			}
			if (url.endsWith("/api/v1/media/presign")) {
				const body = await readJsonBody(input, init);
				if (body.purpose === "cover") {
					return jsonResponse({
						data: {
							mediaId: "media-cover-1",
							uploadUrl: "http://localhost:9000/qafia-media/covers/c1.png",
							method: "PUT",
							headers: { "Content-Type": "image/png" },
							expiresIn: 300,
						},
					});
				}
				return jsonResponse({
					data: {
						mediaId: "media-avatar-1",
						uploadUrl: "http://localhost:9000/qafia-media/avatars/a1.png",
						method: "PUT",
						headers: { "Content-Type": "image/png" },
						expiresIn: 300,
					},
				});
			}
			if (url.endsWith("/api/v1/media/media-avatar-1/confirm")) {
				return jsonResponse({
					data: {
						mediaId: "media-avatar-1",
						purpose: "avatar",
						url: "http://localhost:9000/qafia-media/avatars/a1.png",
						mimeType: "image/png",
						sizeBytes: 128,
						confirmedAt: "2026-12-16T09:00:00Z",
					},
				});
			}
			if (url.endsWith("/api/v1/media/media-cover-1/confirm")) {
				return errorResponse(
					"VALIDATION_ERROR",
					"Uploaded image failed magic-byte verification.",
					422,
				);
			}
			return errorResponse("NOT_FOUND", "Not found", 404);
		});
		vi.stubGlobal("fetch", s3FetchSpy);

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: s3FetchSpy,
		});

		renderWithRouter("/settings", client, {
			initialSession: makeSession(),
		});

		const avatarInput = screen.getByLabelText(/Upload avatar/i);
		const coverInput = screen.getByLabelText(/Upload cover/i);
		const mediaCallsCount = () =>
			s3FetchSpy.mock.calls.filter(([arg]) =>
				requestUrl(arg).includes("/media/"),
			).length;
		expect(mediaCallsCount()).toBe(0);

		fireEvent.change(avatarInput, {
			target: {
				files: [new File(["gif"], "bad.gif", { type: "image/gif" })],
			},
		});
		expect(
			await screen.findByText("Only JPEG, PNG, and WebP images are allowed."),
		).toBeTruthy();
		expect(mediaCallsCount()).toBe(0);

		const bigAvatar = new File(["x"], "big.png", { type: "image/png" });
		Object.defineProperty(bigAvatar, "size", { value: 2 * 1024 * 1024 + 1 });
		fireEvent.change(avatarInput, { target: { files: [bigAvatar] } });
		expect(
			await screen.findByText("Avatar image must be between 1 byte and 2 MB."),
		).toBeTruthy();
		expect(mediaCallsCount()).toBe(0);

		const bigCover = new File(["x"], "big-cover.png", { type: "image/png" });
		Object.defineProperty(bigCover, "size", { value: 5 * 1024 * 1024 + 1 });
		fireEvent.change(coverInput, { target: { files: [bigCover] } });
		expect(
			await screen.findByText("Cover image must be between 1 byte and 5 MB."),
		).toBeTruthy();
		expect(mediaCallsCount()).toBe(0);

		const validPng = new File(
			[new Uint8Array([137, 80, 78, 71])],
			"avatar.png",
			{
				type: "image/png",
			},
		);
		fireEvent.change(avatarInput, { target: { files: [validPng] } });

		expect(await screen.findByText("Avatar updated.")).toBeTruthy();
		const s3PutCall = s3FetchSpy.mock.calls.find(([arg]) =>
			requestUrl(arg).startsWith("http://localhost:9000/"),
		);
		expect(s3PutCall).toBeTruthy();
		const putHeaders = requestHeaders(s3PutCall?.[0] ?? "", s3PutCall?.[1]);
		expect(putHeaders.has("Authorization")).toBe(false);
		expect(s3PutCall?.[1]?.credentials).toBeUndefined();

		fireEvent.change(coverInput, { target: { files: [validPng] } });
		expect(
			await screen.findByText("Uploaded image failed magic-byte verification."),
		).toBeTruthy();
	});

	it("saves languages, resends verification, changes password, deletes account (password & Google), and persists theme with rollback on error", async () => {
		let failTheme = false;
		const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
			const url = requestUrl(input);
			const method = requestMethod(input, init);
			if (url.endsWith("/api/v1/languages")) {
				return jsonResponse({ data: SAMPLE_LANGUAGES });
			}
			if (url.endsWith("/api/v1/users/me/languages") && method === "PUT") {
				const body = await readJsonBody(input, init);
				return jsonResponse({
					data: makeUser({
						primaryLanguage: String(body.primaryLanguage),
						selectedLanguages: (body.selectedLanguages as string[]) ?? [],
					}),
				});
			}
			if (url.endsWith("/api/v1/auth/resend-verification")) {
				return jsonResponse({
					data: { sent: true, alreadyVerified: false },
				});
			}
			if (url.endsWith("/api/v1/auth/change-password")) {
				const body = await readJsonBody(input, init);
				if (body.currentPassword === "wrong") {
					return errorResponse(
						"INVALID_CREDENTIALS",
						"Current password is incorrect.",
						401,
					);
				}
				return jsonResponse({
					data: makeSession({ emailVerified: true }),
				});
			}
			if (url.endsWith("/api/v1/users/me") && method === "PATCH") {
				if (failTheme) {
					return errorResponse("INTERNAL_ERROR", "Could not save theme.", 500);
				}
				const body = await readJsonBody(input, init);
				return jsonResponse({
					data: makeUser({ theme: String(body.theme ?? "light") }),
				});
			}
			if (url.endsWith("/api/v1/users/me") && method === "DELETE") {
				const body = await readJsonBody(input, init);
				if (!body.password && !body.googleIdToken) {
					return errorResponse("UNAUTHENTICATED", "Step-up required", 401);
				}
				return new Response(null, { status: 204 });
			}
			return errorResponse("NOT_FOUND", "Not found", 404);
		});

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});

		renderWithRouter("/settings?tab=languages", client, {
			initialSession: makeSession({
				selectedLanguages: ["en"],
				primaryLanguage: "en",
			}),
		});

		fireEvent.click(await screen.findByLabelText(/Turkish/));
		fireEvent.click(screen.getByRole("button", { name: "Save languages" }));
		expect(
			await screen.findByText("Language preferences updated."),
		).toBeTruthy();

		fireEvent.click(screen.getByRole("tab", { name: "Appearance" }));
		const main = screen.getByRole("main");
		fireEvent.click(within(main).getByRole("button", { name: /Dark/ }));
		expect(
			await within(main).findByText("Appearance saved (dark)."),
		).toBeTruthy();
		expect(document.documentElement.dataset.theme).toBe("dark");
		expect(window.localStorage.getItem(THEME_STORAGE_KEY)).toBe("dark");

		failTheme = true;
		fireEvent.click(within(main).getByRole("button", { name: /Light/ }));
		expect(await within(main).findByText("Could not save theme.")).toBeTruthy();
		expect(document.documentElement.dataset.theme).toBe("dark");

		fireEvent.click(screen.getByRole("tab", { name: "Account & Security" }));
		const securityMain = screen.getByRole("main");
		fireEvent.click(
			within(securityMain).getByRole("button", {
				name: "Resend verification email",
			}),
		);
		expect(
			await within(securityMain).findByText(
				"Verification email sent. Check your inbox.",
			),
		).toBeTruthy();

		fireEvent.change(screen.getByLabelText("Current password"), {
			target: { value: "wrong" },
		});
		fireEvent.change(screen.getByLabelText("New password"), {
			target: { value: "NewStrongPass123" },
		});
		fireEvent.change(screen.getByLabelText("Confirm new password"), {
			target: { value: "NewStrongPass123" },
		});
		fireEvent.click(screen.getByRole("button", { name: "Update password" }));
		expect(
			await screen.findByText("Current password is incorrect."),
		).toBeTruthy();

		fireEvent.change(screen.getByLabelText("Current password"), {
			target: { value: "OldStrongPass123" },
		});
		fireEvent.click(screen.getByRole("button", { name: "Update password" }));
		expect(await screen.findByText("Password updated.")).toBeTruthy();
		expect(
			(screen.getByLabelText("Current password") as HTMLInputElement).value,
		).toBe("");

		fireEvent.click(
			screen.getByLabelText(/I understand this permanently deletes/),
		);
		fireEvent.change(screen.getByLabelText("Confirm with current password"), {
			target: { value: "NewStrongPass123" },
		});
		fireEvent.click(screen.getByRole("button", { name: "Delete account" }));
		await waitFor(() => {
			expect(screen.getByTestId("location-probe").textContent).toBe("/");
		});

		cleanup();

		let triggerGoogleToken: ((token: string) => void) | undefined;
		renderWithRouter("/settings?tab=security", client, {
			initialSession: makeSession(),
			googleClientId: "test-google-client-id",
			onMockDeleteGoogleCredential: (trigger) => {
				triggerGoogleToken = trigger;
			},
		});

		fireEvent.click(
			screen.getByLabelText(/I understand this permanently deletes/),
		);
		fireEvent.click(
			screen.getByRole("button", { name: "Confirm with Google instead" }),
		);
		act(() => {
			triggerGoogleToken?.("fresh-google-id-token");
		});
		fireEvent.click(screen.getByRole("button", { name: "Delete account" }));
		await waitFor(() => {
			expect(screen.getByTestId("location-probe").textContent).toBe("/");
		});
	});
});
