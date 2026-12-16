import {
	type ApiClient,
	type Language,
	type PrivateUser,
	type Session,
	createApiClient,
	extractApiErrorMessage,
	normalizeApiBaseUrl,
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
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AppRoutes } from "./App";
import { AppProviders, THEME_STORAGE_KEY } from "./app/providers";

const SAMPLE_LANGUAGES: Language[] = [
	{ code: "en", name: "English", nativeName: "English", direction: "ltr" },
	{ code: "ur", name: "Urdu", nativeName: "اردو", direction: "rtl" },
	{ code: "tr", name: "Turkish", nativeName: "Türkçe", direction: "ltr" },
	{ code: "bn", name: "Bengali", nativeName: "বাংলা", direction: "ltr" },
	{ code: "ar", name: "Arabic", nativeName: "العربية", direction: "rtl" },
];

function mockMatchMedia(prefersDark: boolean) {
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

function renderAppAt(
	initialPath: string,
	apiClient: ApiClient,
	prefersDark = false,
	initialSession?: Session | null,
) {
	mockMatchMedia(prefersDark);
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
			initialSession={initialSession}
			skipInitialRefresh={initialSession === undefined}
		>
			<MemoryRouter initialEntries={[initialPath]}>
				<AppRoutes />
			</MemoryRouter>
		</AppProviders>,
	);
}

function makeSession(overrides: Partial<PrivateUser> = {}): Session {
	return {
		accessToken: "jwt-access-1",
		expiresIn: 900,
		user: {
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
			followersCount: 0,
			followingCount: 0,
			poemsCount: 0,
			createdAt: "2026-12-15T00:00:00Z",
			...overrides,
		},
	};
}

describe("@qafia/api-client helpers", () => {
	it("normalizeApiBaseUrl strips trailing /api/v1 and slashes while preserving origin", () => {
		expect(normalizeApiBaseUrl("http://localhost:8080/api/v1")).toBe(
			"http://localhost:8080",
		);
		expect(normalizeApiBaseUrl("http://localhost:8080/api/v1/")).toBe(
			"http://localhost:8080",
		);
		expect(normalizeApiBaseUrl("https://api.qafia.app/")).toBe(
			"https://api.qafia.app",
		);
		expect(normalizeApiBaseUrl("/api/v1/")).toBe("");
	});

	it("createApiClient requests /api/v1/languages without doubling /api/v1", async () => {
		const fetchSpy = vi.fn<typeof fetch>().mockResolvedValue(
			new Response(JSON.stringify({ data: SAMPLE_LANGUAGES }), {
				status: 200,
				headers: { "Content-Type": "application/json" },
			}),
		);
		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchSpy,
		});
		const { data, error } = await client.GET("/api/v1/languages");
		expect(error).toBeUndefined();
		expect(data?.data).toHaveLength(5);
		const firstCallArg = fetchSpy.mock.calls[0]?.[0];
		const requestedUrl =
			firstCallArg instanceof Request ? firstCallArg.url : String(firstCallArg);
		expect(requestedUrl).toBe("http://localhost:8080/api/v1/languages");
	});

	it("extractApiErrorMessage reads Qafia error envelopes and falls back safely", () => {
		expect(
			extractApiErrorMessage(
				{
					error: {
						code: "SERVICE_UNAVAILABLE",
						message: "Database unavailable.",
						requestId: "req-123",
					},
				},
				"Fallback message",
			),
		).toBe("Database unavailable.");

		expect(extractApiErrorMessage(null, "Fallback message")).toBe(
			"Fallback message",
		);
		expect(
			extractApiErrorMessage({ unexpected: true }, "Fallback message"),
		).toBe("Fallback message");
		expect(
			extractApiErrorMessage(new Error('{"raw":"json"}'), "Fallback message"),
		).toBe("Fallback message");
		expect(
			extractApiErrorMessage(
				new Error("Network connection lost"),
				"Fallback message",
			),
		).toBe("Network connection lost");
	});
});

describe("Qafia Web Shell & Routes", () => {
	beforeEach(() => {
		window.localStorage.clear();
		delete document.documentElement.dataset.theme;
	});

	afterEach(() => {
		cleanup();
		vi.restoreAllMocks();
	});

	it("renders Loading skeleton with aria-busy=true while fetching languages", async () => {
		const pendingClient = {
			GET: vi.fn(() => new Promise(() => {})),
		} as unknown as ApiClient;

		renderAppAt("/", pendingClient);
		const loadingRegion = screen.getByLabelText("Loading active languages");
		expect(loadingRegion.getAttribute("aria-busy")).toBe("true");
		expect(screen.getAllByTestId("language-skeleton")).toHaveLength(5);
	});

	it("renders Populated language cards with explicit lang and dir attributes", async () => {
		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: vi.fn<typeof fetch>().mockResolvedValue(
				new Response(JSON.stringify({ data: SAMPLE_LANGUAGES }), {
					status: 200,
					headers: { "Content-Type": "application/json" },
				}),
			),
		});

		renderAppAt("/", client);

		const main = screen.getByRole("main");
		const urduNative = await within(main).findByText("اردو");
		expect(urduNative.getAttribute("lang")).toBe("ur");
		expect(urduNative.getAttribute("dir")).toBe("rtl");

		const arabicNative = within(main).getByText("العربية");
		expect(arabicNative.getAttribute("lang")).toBe("ar");
		expect(arabicNative.getAttribute("dir")).toBe("rtl");

		const turkishNative = within(main).getByText("Türkçe");
		expect(turkishNative.getAttribute("lang")).toBe("tr");
		expect(turkishNative.getAttribute("dir")).toBe("ltr");

		const bengaliNative = within(main).getByText("বাংলা");
		expect(bengaliNative.getAttribute("lang")).toBe("bn");
		expect(bengaliNative.getAttribute("dir")).toBe("ltr");

		const rightRail = screen.getByLabelText(
			"Reading preferences and legal links",
		);
		const railUrdu = within(rightRail).getByText("اردو").closest("li");
		expect(railUrdu?.getAttribute("lang")).toBe("ur");
		expect(railUrdu?.getAttribute("dir")).toBe("rtl");
	});

	it("renders Empty state message and Refresh button", async () => {
		const fetchMock = vi
			.fn<typeof fetch>()
			.mockResolvedValueOnce(
				new Response(JSON.stringify({ data: [] }), {
					status: 200,
					headers: { "Content-Type": "application/json" },
				}),
			)
			.mockResolvedValueOnce(
				new Response(JSON.stringify({ data: SAMPLE_LANGUAGES }), {
					status: 200,
					headers: { "Content-Type": "application/json" },
				}),
			);
		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});

		renderAppAt("/", client);

		expect(
			await screen.findByText("No active languages configured yet."),
		).toBeTruthy();

		fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
		expect(
			await within(screen.getByRole("main")).findByText("اردو"),
		).toBeTruthy();
	});

	it("renders safe Error message and recovers on Retry", async () => {
		const fetchMock = vi
			.fn<typeof fetch>()
			.mockResolvedValueOnce(
				new Response(
					JSON.stringify({
						error: {
							code: "SERVICE_UNAVAILABLE",
							message: "Database unavailable.",
							requestId: "req-42",
						},
					}),
					{
						status: 503,
						headers: { "Content-Type": "application/json" },
					},
				),
			)
			.mockResolvedValueOnce(
				new Response(JSON.stringify({ data: SAMPLE_LANGUAGES }), {
					status: 200,
					headers: { "Content-Type": "application/json" },
				}),
			);
		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchMock,
		});

		renderAppAt("/", client);

		const alert = await screen.findByRole("alert");
		expect(alert.textContent).toContain("Database unavailable.");
		expect(alert.textContent).not.toContain("SERVICE_UNAVAILABLE");
		expect(alert.textContent).not.toContain("{");

		fireEvent.click(screen.getByRole("button", { name: "Retry" }));
		expect(
			await within(screen.getByRole("main")).findByText("اردو"),
		).toBeTruthy();
	});

	it("switches theme light -> dark -> system, updates html data-theme, and persists qafia:theme", async () => {
		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: vi.fn<typeof fetch>().mockResolvedValue(
				new Response(JSON.stringify({ data: SAMPLE_LANGUAGES }), {
					status: 200,
					headers: { "Content-Type": "application/json" },
				}),
			),
		});

		renderAppAt("/", client, true);
		expect(document.documentElement.dataset.theme).toBe("dark");

		fireEvent.click(screen.getByRole("button", { name: "Light" }));
		await waitFor(() => {
			expect(document.documentElement.dataset.theme).toBe("light");
		});
		expect(window.localStorage.getItem(THEME_STORAGE_KEY)).toBe("light");

		fireEvent.click(screen.getByRole("button", { name: "Dark" }));
		await waitFor(() => {
			expect(document.documentElement.dataset.theme).toBe("dark");
		});
		expect(window.localStorage.getItem(THEME_STORAGE_KEY)).toBe("dark");

		fireEvent.click(screen.getByRole("button", { name: "System" }));
		await waitFor(() => {
			expect(document.documentElement.dataset.theme).toBe("dark");
		});
		expect(window.localStorage.getItem(THEME_STORAGE_KEY)).toBe("system");
	});

	it("renders /terms, /privacy, and 404 routes with back-to-home links", () => {
		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: vi.fn<typeof fetch>(),
		});

		renderAppAt("/terms", client);
		expect(
			screen.getByRole("heading", { name: "Terms of Service" }),
		).toBeTruthy();
		expect(screen.getByText(/retain full copyright/i)).toBeTruthy();
		expect(screen.getByText(/Google Gemini/i)).toBeTruthy();
		expect(
			screen.getByRole("link", { name: "Back to Home" }).getAttribute("href"),
		).toBe("/");

		cleanup();
		renderAppAt("/privacy", client);
		expect(
			screen.getByRole("heading", { name: "Privacy Policy" }),
		).toBeTruthy();
		expect(
			screen.getByRole("heading", { name: /HttpOnly Auth Cookies/i }),
		).toBeTruthy();
		expect(screen.getByText(/Google Gemini/i)).toBeTruthy();
		expect(
			screen.getByRole("link", { name: "Back to Home" }).getAttribute("href"),
		).toBe("/");

		cleanup();
		renderAppAt("/unknown-route", client);
		expect(
			screen.getByRole("heading", { name: "Page not found" }),
		).toBeTruthy();
		expect(
			screen.getByRole("link", { name: "Return Home" }).getAttribute("href"),
		).toBe("/");
	});

	it("renders guest, authenticated user, and admin shell navigation slots", async () => {
		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: vi.fn<typeof fetch>().mockResolvedValue(
				new Response(JSON.stringify({ data: SAMPLE_LANGUAGES }), {
					status: 200,
					headers: { "Content-Type": "application/json" },
				}),
			),
		});

		renderAppAt("/", client);

		const primaryNav = screen.getByRole("navigation", {
			name: "Primary navigation",
		});
		expect(
			within(primaryNav)
				.getByRole("link", { name: "Home" })
				.getAttribute("href"),
		).toBe("/");
		expect(
			within(primaryNav)
				.getByRole("link", { name: "Sign in" })
				.getAttribute("href"),
		).toBe("/login");
		expect(
			within(primaryNav)
				.getByRole("link", { name: "Join" })
				.getAttribute("href"),
		).toBe("/register");
		expect(within(primaryNav).getByText("Explore")).toBeTruthy();
		expect(
			within(primaryNav)
				.getByRole("link", { name: "Write" })
				.getAttribute("href"),
		).toBe("/write");
		expect(within(primaryNav).getByText("Notifications")).toBeTruthy();
		expect(within(primaryNav).queryByText("Admin")).toBeNull();

		const mobileNav = screen.getByRole("navigation", {
			name: "Mobile navigation",
		});
		expect(
			within(mobileNav)
				.getByRole("link", { name: "Profile" })
				.getAttribute("href"),
		).toBe("/login");

		const rightRail = screen.getByLabelText(
			"Reading preferences and legal links",
		);
		expect(within(rightRail).getByRole("link", { name: "Terms" })).toBeTruthy();
		expect(
			within(rightRail).getByRole("link", { name: "Privacy" }),
		).toBeTruthy();
		expect(await within(rightRail).findByText("اردو")).toBeTruthy();

		cleanup();
		renderAppAt("/", client, false, makeSession({ role: "user" }));
		const authPrimaryNav = screen.getByRole("navigation", {
			name: "Primary navigation",
		});
		expect(
			within(authPrimaryNav)
				.getByRole("link", { name: "Profile" })
				.getAttribute("href"),
		).toBe("/u/mir_taqi");
		expect(
			within(authPrimaryNav)
				.getByRole("link", { name: "Settings" })
				.getAttribute("href"),
		).toBe("/settings");
		expect(within(authPrimaryNav).queryByText("Admin")).toBeNull();
		const authMobileNav = screen.getByRole("navigation", {
			name: "Mobile navigation",
		});
		expect(
			within(authMobileNav)
				.getByRole("link", { name: "Profile" })
				.getAttribute("href"),
		).toBe("/u/mir_taqi");

		cleanup();
		renderAppAt("/", client, false, makeSession({ role: "admin" }));
		const adminPrimaryNav = screen.getByRole("navigation", {
			name: "Primary navigation",
		});
		expect(within(adminPrimaryNav).getByText("Admin")).toBeTruthy();
	});
});
