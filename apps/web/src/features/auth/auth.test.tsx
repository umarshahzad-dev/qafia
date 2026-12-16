import {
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
} from "@testing-library/react";
import { StrictMode } from "react";
import { MemoryRouter, Route, Routes } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AppRoutes } from "../../App";
import { CSRF_HEADER_NAME, CSRF_HEADER_VALUE, useAuth } from "../../app/auth";
import { AppProviders, THEME_STORAGE_KEY } from "../../app/providers";
import { AppShell } from "../../app/shell";
import { draftStorageKey, writeDraftBackup } from "../editor/draftStorage";
import { LoginPage, RegisterPage } from "./AuthEntryPages";

const SAMPLE_LANGUAGES = [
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
		accessToken: "jwt-access-token-1",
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

function createTestQueryClient() {
	return new QueryClient({
		defaultOptions: {
			queries: {
				retry: false,
			},
		},
	});
}

function requestUrl(input: RequestInfo | URL): string {
	return input instanceof Request ? input.url : String(input);
}

function requestHeaders(input: RequestInfo | URL, init?: RequestInit): Headers {
	if (input instanceof Request) {
		return input.headers;
	}
	return new Headers(init?.headers);
}

describe("M1-1c Web Auth Provider & Auth Screens", () => {
	beforeEach(() => {
		mockMatchMedia(false);
		window.localStorage.clear();
		window.sessionStorage.clear();
		delete document.documentElement.dataset.theme;
	});

	afterEach(() => {
		cleanup();
		vi.restoreAllMocks();
	});

	it("deduplicates initial /auth/refresh under StrictMode, sends CSRF header, syncs theme, and stores no tokens in web storage", async () => {
		const session = makeSession({ theme: "dark", emailVerified: true });
		const fetchSpy = vi.fn<typeof fetch>().mockImplementation(async (input) => {
			const url = requestUrl(input);
			if (url.endsWith("/api/v1/auth/refresh")) {
				return jsonResponse({ data: session }, 200);
			}
			if (url.endsWith("/api/v1/languages")) {
				return jsonResponse({ data: SAMPLE_LANGUAGES }, 200);
			}
			return jsonResponse({}, 404);
		});

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchSpy,
			credentials: "include",
		});

		render(
			<StrictMode>
				<AppProviders queryClient={createTestQueryClient()} apiClient={client}>
					<MemoryRouter initialEntries={["/"]}>
						<AppRoutes />
					</MemoryRouter>
				</AppProviders>
			</StrictMode>,
		);

		await waitFor(() => {
			expect(screen.getAllByText("@mir_taqi").length).toBeGreaterThan(0);
		});

		const refreshCalls = fetchSpy.mock.calls.filter(([input]) =>
			requestUrl(input).endsWith("/api/v1/auth/refresh"),
		);
		expect(refreshCalls).toHaveLength(1);
		const [refreshInput, refreshInit] = refreshCalls[0] ?? [];
		expect(refreshInput).toBeDefined();
		expect(
			requestHeaders(refreshInput as RequestInfo | URL, refreshInit).get(
				CSRF_HEADER_NAME,
			),
		).toBe(CSRF_HEADER_VALUE);

		expect(document.documentElement.dataset.theme).toBe("dark");
		expect(window.localStorage.getItem(THEME_STORAGE_KEY)).toBe("dark");
		expect(Object.keys(window.localStorage)).toEqual([THEME_STORAGE_KEY]);
		expect(window.sessionStorage.length).toBe(0);
	});

	it("retries once after 401 UNAUTHENTICATED via single-flight refresh and clears cache on logout", async () => {
		let meCalls = 0;
		const refreshedSession: Session = {
			accessToken: "jwt-access-token-2",
			expiresIn: 900,
			user: makeUser({ emailVerified: true, displayName: "Updated Poet" }),
		};

		const fetchSpy = vi.fn<typeof fetch>().mockImplementation(async (input) => {
			const url = requestUrl(input);
			if (url.endsWith("/api/v1/auth/me")) {
				meCalls += 1;
				if (meCalls === 1) {
					return errorResponse("UNAUTHENTICATED", "Access token expired.", 401);
				}
				expect(requestHeaders(input).get("Authorization")).toBe(
					"Bearer jwt-access-token-2",
				);
				return jsonResponse({ data: refreshedSession.user }, 200);
			}
			if (url.endsWith("/api/v1/auth/refresh")) {
				return jsonResponse({ data: refreshedSession }, 200);
			}
			if (url.endsWith("/api/v1/auth/logout")) {
				expect(requestHeaders(input).get(CSRF_HEADER_NAME)).toBe(
					CSRF_HEADER_VALUE,
				);
				return new Response(null, { status: 204 });
			}
			return jsonResponse({ data: SAMPLE_LANGUAGES }, 200);
		});

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchSpy,
			credentials: "include",
		});
		const queryClient = createTestQueryClient();
		queryClient.setQueryData(["languages"], SAMPLE_LANGUAGES);

		function Probe() {
			const { status, user, refreshUser, logout } = useAuth();
			return (
				<div>
					<span data-testid="auth-status">{status}</span>
					<span data-testid="auth-name">{user?.displayName ?? "none"}</span>
					<button type="button" onClick={() => void refreshUser()}>
						Fetch me
					</button>
					<button type="button" onClick={() => void logout()}>
						Logout probe
					</button>
				</div>
			);
		}

		render(
			<AppProviders
				queryClient={queryClient}
				apiClient={client}
				initialSession={makeSession({ emailVerified: true })}
			>
				<Probe />
			</AppProviders>,
		);

		fireEvent.click(screen.getByRole("button", { name: "Fetch me" }));
		await waitFor(() => {
			expect(screen.getByTestId("auth-name").textContent).toBe("Updated Poet");
		});
		expect(meCalls).toBe(2);

		fireEvent.click(screen.getByRole("button", { name: "Logout probe" }));
		await waitFor(() => {
			expect(screen.getByTestId("auth-status").textContent).toBe(
				"unauthenticated",
			);
		});
		expect(queryClient.getQueryCache().getAll()).toHaveLength(0);
	});

	it("renders guest shell controls, unverified sticky banner resend states, and dismisses when alreadyVerified", async () => {
		const guestClient = createApiClient("http://localhost:8080/api/v1", {
			fetch: vi.fn<typeof fetch>().mockImplementation(async (input) => {
				if (requestUrl(input).endsWith("/api/v1/languages")) {
					return jsonResponse({ data: SAMPLE_LANGUAGES }, 200);
				}
				return errorResponse("UNAUTHENTICATED", "No cookie.", 401);
			}),
		});

		render(
			<AppProviders
				queryClient={createTestQueryClient()}
				apiClient={guestClient}
				skipInitialRefresh
			>
				<MemoryRouter initialEntries={["/"]}>
					<AppRoutes />
				</MemoryRouter>
			</AppProviders>,
		);

		expect(
			screen.getAllByRole("link", { name: "Sign in" }).length,
		).toBeGreaterThan(0);
		expect(
			screen.getAllByRole("link", { name: "Join" }).length,
		).toBeGreaterThan(0);
		expect(screen.queryByLabelText("Email verification required")).toBeNull();

		cleanup();

		let resendAttempt = 0;
		const verifiedUser = makeUser({ emailVerified: true });
		const unverifiedClient = createApiClient("http://localhost:8080/api/v1", {
			fetch: vi.fn<typeof fetch>().mockImplementation(async (input) => {
				const url = requestUrl(input);
				if (url.endsWith("/api/v1/languages")) {
					return jsonResponse({ data: SAMPLE_LANGUAGES }, 200);
				}
				if (url.endsWith("/api/v1/auth/resend-verification")) {
					resendAttempt += 1;
					if (resendAttempt === 1) {
						return errorResponse(
							"RATE_LIMITED",
							"Please wait before requesting another email.",
							429,
						);
					}
					if (resendAttempt === 2) {
						return jsonResponse(
							{ data: { sent: true, alreadyVerified: false } },
							200,
						);
					}
					return jsonResponse(
						{ data: { sent: false, alreadyVerified: true } },
						200,
					);
				}
				if (url.endsWith("/api/v1/auth/me")) {
					return jsonResponse({ data: verifiedUser }, 200);
				}
				return jsonResponse({}, 404);
			}),
		});

		render(
			<AppProviders
				queryClient={createTestQueryClient()}
				apiClient={unverifiedClient}
				initialSession={makeSession({ emailVerified: false })}
			>
				<MemoryRouter initialEntries={["/"]}>
					<AppRoutes />
				</MemoryRouter>
			</AppProviders>,
		);

		expect(screen.getByLabelText("Email verification required")).toBeTruthy();

		const resendBtn = screen.getByRole("button", {
			name: "Resend verification email",
		});

		fireEvent.click(resendBtn);
		expect((await screen.findByRole("alert")).textContent).toContain(
			"Please wait before requesting another email.",
		);

		fireEvent.click(resendBtn);
		expect((await screen.findByRole("status")).textContent).toContain(
			"Verification email sent.",
		);

		fireEvent.click(resendBtn);
		await waitFor(() => {
			expect(screen.queryByLabelText("Email verification required")).toBeNull();
		});
	});

	it("handles /login success with safe ?next=, blocks unsafe //next, shows 401 errors, and redirects when authenticated", async () => {
		const session = makeSession({ emailVerified: true });
		let shouldSucceed = false;

		const fetchSpy = vi.fn<typeof fetch>().mockImplementation(async (input) => {
			const url = requestUrl(input);
			if (url.endsWith("/api/v1/auth/login")) {
				if (!shouldSucceed) {
					return errorResponse(
						"INVALID_CREDENTIALS",
						"Invalid email or password.",
						401,
					);
				}
				return jsonResponse({ data: session }, 200);
			}
			if (url.endsWith("/api/v1/languages")) {
				return jsonResponse({ data: SAMPLE_LANGUAGES }, 200);
			}
			return jsonResponse({}, 404);
		});

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchSpy,
		});

		render(
			<AppProviders
				queryClient={createTestQueryClient()}
				apiClient={client}
				skipInitialRefresh
			>
				<MemoryRouter initialEntries={["/login?next=/terms"]}>
					<AppRoutes />
				</MemoryRouter>
			</AppProviders>,
		);

		fireEvent.change(screen.getByLabelText("Email"), {
			target: { value: "poet@example.com" },
		});
		fireEvent.change(screen.getByLabelText("Password"), {
			target: { value: "wrong-pass" },
		});
		fireEvent.click(screen.getByRole("button", { name: "Sign in" }));

		const alert = await screen.findByRole("alert");
		expect(alert.textContent).toContain("Invalid email or password.");
		expect(alert.textContent).not.toContain("INVALID_CREDENTIALS");

		shouldSucceed = true;
		fireEvent.change(screen.getByLabelText("Password"), {
			target: { value: "correct-passphrase" },
		});
		fireEvent.click(screen.getByRole("button", { name: "Sign in" }));

		expect(
			await screen.findByRole("heading", { name: "Terms of Service" }),
		).toBeTruthy();

		cleanup();

		render(
			<AppProviders
				queryClient={createTestQueryClient()}
				apiClient={client}
				initialSession={session}
			>
				<MemoryRouter initialEntries={["/login?next=//evil.example"]}>
					<AppRoutes />
				</MemoryRouter>
			</AppProviders>,
		);

		expect(
			await screen.findByRole("heading", { name: "Living Languages of Qafia" }),
		).toBeTruthy();
	});

	it("validates /register fields, enforces primaryLanguage in selectedLanguages, maps inline server field errors, and signs in on 201", async () => {
		const session = makeSession({ emailVerified: false });
		let registerAttempt = 0;

		const fetchSpy = vi.fn<typeof fetch>().mockImplementation(async (input) => {
			const url = requestUrl(input);
			if (url.endsWith("/api/v1/languages")) {
				return jsonResponse({ data: SAMPLE_LANGUAGES }, 200);
			}
			if (url.endsWith("/api/v1/auth/register")) {
				registerAttempt += 1;
				if (registerAttempt === 1) {
					return errorResponse(
						"USERNAME_TAKEN",
						"That username is already taken.",
						409,
						{ username: ["This username is already taken."] },
					);
				}
				return jsonResponse({ data: session }, 201);
			}
			return jsonResponse({}, 404);
		});

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchSpy,
		});

		render(
			<AppProviders
				queryClient={createTestQueryClient()}
				apiClient={client}
				skipInitialRefresh
			>
				<MemoryRouter initialEntries={["/register"]}>
					<AppRoutes />
				</MemoryRouter>
			</AppProviders>,
		);

		const urduCheckbox = (await screen.findByLabelText(
			/Urdu/,
		)) as HTMLInputElement;
		fireEvent.click(urduCheckbox);

		const primarySelect = screen.getByLabelText(
			"Primary language",
		) as HTMLSelectElement;
		expect(Array.from(primarySelect.options).map((opt) => opt.value)).toEqual([
			"en",
			"ur",
		]);

		fireEvent.change(primarySelect, { target: { value: "ur" } });
		expect(primarySelect.value).toBe("ur");

		// Unchecking the active primary language keeps invariant primaryLanguage ∈ selectedLanguages
		fireEvent.click(urduCheckbox);
		expect(primarySelect.value).toBe("en");

		// Trigger client validation first
		fireEvent.click(screen.getByRole("button", { name: "Create account" }));
		expect(
			await screen.findByText(/Username must be 3–30 lowercase letters/),
		).toBeTruthy();

		// Fill valid form and hit server 409 inline field error
		fireEvent.change(screen.getByLabelText("Email"), {
			target: { value: "poet@example.com" },
		});
		fireEvent.change(screen.getByLabelText("Username"), {
			target: { value: "taken_user" },
		});
		fireEvent.change(screen.getByLabelText("Display name"), {
			target: { value: "Mir Taqi" },
		});
		fireEvent.change(screen.getByLabelText("Password"), {
			target: { value: "my-secret-passphrase" },
		});
		fireEvent.click(screen.getByLabelText(/at least 13 years old/i));
		fireEvent.click(screen.getByLabelText(/I accept the/i));

		fireEvent.click(screen.getByRole("button", { name: "Create account" }));
		expect(
			await screen.findByText("This username is already taken."),
		).toBeTruthy();
		expect(screen.getByLabelText("Username").getAttribute("aria-invalid")).toBe(
			"true",
		);

		fireEvent.change(screen.getByLabelText("Username"), {
			target: { value: "mir_taqi" },
		});
		fireEvent.click(screen.getByRole("button", { name: "Create account" }));

		expect(
			await screen.findByLabelText("Email verification required"),
		).toBeTruthy();
		expect(
			await screen.findByRole("heading", { name: "Living Languages of Qafia" }),
		).toBeTruthy();
	});

	it("hides Google auth when unset, handles 422 ONBOARDING_REQUIRED + 409 EMAIL_EXISTS_UNVERIFIED + 200 login", async () => {
		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: vi.fn<typeof fetch>(),
		});

		render(
			<AppProviders
				queryClient={createTestQueryClient()}
				apiClient={client}
				skipInitialRefresh
			>
				<MemoryRouter initialEntries={["/login"]}>
					<AppRoutes />
				</MemoryRouter>
			</AppProviders>,
		);
		expect(screen.queryByTestId("google-signin-button")).toBeNull();
		cleanup();

		const session = makeSession({ emailVerified: true });
		const capturedBodies: unknown[] = [];

		const googleFetch = vi
			.fn<typeof fetch>()
			.mockImplementation(async (input) => {
				const url = requestUrl(input);
				if (url.endsWith("/api/v1/languages")) {
					return jsonResponse({ data: SAMPLE_LANGUAGES }, 200);
				}
				if (url.endsWith("/api/v1/auth/google")) {
					const body = JSON.parse(
						await (input as Request).clone().text(),
					) as Record<string, unknown>;
					capturedBodies.push(body);
					if (body.idToken === "conflict-token") {
						return errorResponse(
							"EMAIL_EXISTS_UNVERIFIED",
							"Verify your email first.",
							409,
						);
					}
					if (body.idToken === "new-user-token" && !body.username) {
						return errorResponse(
							"ONBOARDING_REQUIRED",
							"Complete your profile.",
							422,
						);
					}
					return jsonResponse({ data: session }, 200);
				}
				return jsonResponse({}, 404);
			});

		const googleClient = createApiClient("http://localhost:8080/api/v1", {
			fetch: googleFetch,
		});

		let triggerCredential: ((idToken: string) => void) | undefined;

		render(
			<AppProviders
				queryClient={createTestQueryClient()}
				apiClient={googleClient}
				skipInitialRefresh
			>
				<MemoryRouter initialEntries={["/register"]}>
					<Routes>
						<Route element={<AppShell />}>
							<Route
								path="/register"
								element={
									<RegisterPage
										googleClientId="test-google-client-id"
										onMockGoogleCredential={(fn) => {
											triggerCredential = fn;
										}}
									/>
								}
							/>
							<Route path="/" element={<h1>Home Target</h1>} />
							<Route path="/login" element={<LoginPage />} />
						</Route>
					</Routes>
				</MemoryRouter>
			</AppProviders>,
		);

		expect(screen.getByTestId("google-signin-button")).toBeTruthy();

		// 409 EMAIL_EXISTS_UNVERIFIED
		act(() => {
			triggerCredential?.("conflict-token");
		});
		expect((await screen.findByRole("alert")).textContent).toContain(
			"Sign in with your password and verify your email first",
		);

		// 422 ONBOARDING_REQUIRED -> 1-step form -> resubmit with idToken + onboarding fields
		act(() => {
			triggerCredential?.("new-user-token");
		});
		expect(
			await screen.findByRole("heading", {
				name: "Finish setting up your Qafia profile",
			}),
		).toBeTruthy();

		const onboardingUsernames = screen.getAllByLabelText("Username");
		const onboardingUsername =
			onboardingUsernames[onboardingUsernames.length - 1];
		if (!onboardingUsername) {
			throw new Error("Missing onboarding username input");
		}
		fireEvent.change(onboardingUsername, { target: { value: "mir_taqi" } });

		const ageCheckboxes = screen.getAllByLabelText(/at least 13 years old/i);
		const ageCheckbox = ageCheckboxes[ageCheckboxes.length - 1];
		const termsCheckboxes = screen.getAllByLabelText(/I accept the/i);
		const termsCheckbox = termsCheckboxes[termsCheckboxes.length - 1];
		if (!ageCheckbox || !termsCheckbox) {
			throw new Error("Missing onboarding consent checkboxes");
		}
		fireEvent.click(ageCheckbox);
		fireEvent.click(termsCheckbox);

		fireEvent.click(
			screen.getByRole("button", { name: "Complete Google sign-up" }),
		);

		expect(
			await screen.findByRole("heading", { name: "Home Target" }),
		).toBeTruthy();
		expect(Object.keys(window.localStorage)).toEqual([THEME_STORAGE_KEY]);
		expect(window.sessionStorage.length).toBe(0);
		expect(capturedBodies.at(-1)).toMatchObject({
			idToken: "new-user-token",
			username: "mir_taqi",
			primaryLanguage: "en",
			selectedLanguages: ["en"],
			ageConfirmed: true,
			termsAccepted: true,
		});
	});

	it("handles /verify-email StrictMode deduplication, /forgot-password, and /reset-password flows", async () => {
		let verifyCalls = 0;
		const verifiedUser = makeUser({ emailVerified: true });

		const fetchSpy = vi.fn<typeof fetch>().mockImplementation(async (input) => {
			const url = requestUrl(input);
			if (url.endsWith("/api/v1/auth/refresh")) {
				return jsonResponse(
					{ data: makeSession({ emailVerified: false }) },
					200,
				);
			}
			if (url.endsWith("/api/v1/auth/verify-email")) {
				verifyCalls += 1;
				return jsonResponse({ data: { verified: true } }, 200);
			}
			if (url.endsWith("/api/v1/auth/me")) {
				return jsonResponse({ data: verifiedUser }, 200);
			}
			if (url.endsWith("/api/v1/auth/forgot-password")) {
				return jsonResponse(
					{
						data: {
							message:
								"If an account matches that email, a password reset link has been sent.",
						},
					},
					200,
				);
			}
			if (url.endsWith("/api/v1/auth/reset-password")) {
				return jsonResponse({ data: { reset: true } }, 200);
			}
			return jsonResponse({ data: SAMPLE_LANGUAGES }, 200);
		});

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchSpy,
		});

		render(
			<StrictMode>
				<AppProviders queryClient={createTestQueryClient()} apiClient={client}>
					<MemoryRouter initialEntries={["/verify-email?token=verify-tok-1"]}>
						<AppRoutes />
					</MemoryRouter>
				</AppProviders>
			</StrictMode>,
		);

		await waitFor(() => {
			expect(screen.getByRole("status").textContent).toContain(
				"Your email address has been verified.",
			);
		});
		expect(verifyCalls).toBe(1);
		await waitFor(() => {
			expect(screen.queryByLabelText("Email verification required")).toBeNull();
		});

		cleanup();

		// Missing token on /verify-email
		render(
			<AppProviders
				queryClient={createTestQueryClient()}
				apiClient={client}
				skipInitialRefresh
			>
				<MemoryRouter initialEntries={["/verify-email"]}>
					<AppRoutes />
				</MemoryRouter>
			</AppProviders>,
		);
		expect((await screen.findByRole("alert")).textContent).toContain(
			"Verification token is missing",
		);

		cleanup();

		// /forgot-password generic confirmation
		render(
			<AppProviders
				queryClient={createTestQueryClient()}
				apiClient={client}
				skipInitialRefresh
			>
				<MemoryRouter initialEntries={["/forgot-password"]}>
					<AppRoutes />
				</MemoryRouter>
			</AppProviders>,
		);
		fireEvent.change(screen.getByLabelText("Email"), {
			target: { value: "poet@example.com" },
		});
		fireEvent.click(screen.getByRole("button", { name: "Send reset link" }));
		expect((await screen.findByRole("status")).textContent).toContain(
			"If an account matches that email",
		);

		cleanup();

		// /reset-password missing token
		render(
			<AppProviders
				queryClient={createTestQueryClient()}
				apiClient={client}
				skipInitialRefresh
			>
				<MemoryRouter initialEntries={["/reset-password"]}>
					<AppRoutes />
				</MemoryRouter>
			</AppProviders>,
		);
		expect((await screen.findByRole("alert")).textContent).toContain(
			"Password reset token is missing",
		);
		expect(
			screen.getByRole("link", { name: "Request a new reset link" }),
		).toBeTruthy();

		cleanup();

		// /reset-password mismatch + valid reset
		render(
			<AppProviders
				queryClient={createTestQueryClient()}
				apiClient={client}
				skipInitialRefresh
			>
				<MemoryRouter initialEntries={["/reset-password?token=reset-tok-1"]}>
					<AppRoutes />
				</MemoryRouter>
			</AppProviders>,
		);
		fireEvent.change(screen.getByLabelText("New password"), {
			target: { value: "new-secret-pass" },
		});
		fireEvent.change(screen.getByLabelText("Confirm new password"), {
			target: { value: "mismatch-pass" },
		});
		fireEvent.click(screen.getByRole("button", { name: "Update password" }));
		expect(await screen.findByText("Passwords do not match.")).toBeTruthy();

		fireEvent.change(screen.getByLabelText("Confirm new password"), {
			target: { value: "new-secret-pass" },
		});
		fireEvent.click(screen.getByRole("button", { name: "Update password" }));
		expect((await screen.findByRole("status")).textContent).toContain(
			"Your password has been reset",
		);
	});

	it("F-10/F-17: ResetPasswordPage clears active session and private query cache on success, and logout purges draft backups", async () => {
		const session = makeSession();
		const qc = createTestQueryClient();
		qc.setQueryData(["languages"], SAMPLE_LANGUAGES);
		qc.setQueryData(["poem", "poem-1", session.user.id], { id: "poem-1" });

		writeDraftBackup(session.user.id, undefined, {
			title: "Draft before logout",
			content: "Should be purged on logout",
			language: "en",
			secondaryLanguages: [],
			hashtags: [],
			dirOverride: null,
		});

		const fetchSpy = vi.fn<typeof fetch>().mockImplementation(async (input) => {
			const url = requestUrl(input);
			if (url.endsWith("/api/v1/auth/reset-password")) {
				return jsonResponse({ data: { reset: true } }, 200);
			}
			if (url.endsWith("/api/v1/auth/logout")) {
				return new Response(null, { status: 204 });
			}
			return jsonResponse({ data: SAMPLE_LANGUAGES }, 200);
		});
		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchSpy,
		});

		render(
			<AppProviders
				queryClient={qc}
				apiClient={client}
				initialSession={session}
				skipInitialRefresh
			>
				<MemoryRouter initialEntries={["/reset-password?token=reset-tok-2"]}>
					<AppRoutes />
				</MemoryRouter>
			</AppProviders>,
		);

		// Authenticated shell shows Sign out before reset
		expect(
			screen.getAllByRole("button", { name: "Sign out" }).length,
		).toBeGreaterThan(0);

		fireEvent.change(screen.getByLabelText("New password"), {
			target: { value: "fresh-secret-pass" },
		});
		fireEvent.change(screen.getByLabelText("Confirm new password"), {
			target: { value: "fresh-secret-pass" },
		});
		fireEvent.click(screen.getByRole("button", { name: "Update password" }));

		expect((await screen.findByRole("status")).textContent).toContain(
			"Your password has been reset",
		);
		// Session cleared -> Sign out button gone, private query cache cleared, public languages preserved
		await waitFor(() => {
			expect(
				screen.queryAllByRole("button", { name: "Sign out" }),
			).toHaveLength(0);
		});
		expect(
			qc.getQueryData(["poem", "poem-1", session.user.id]),
		).toBeUndefined();
		expect(qc.getQueryData(["languages"])).toEqual(SAMPLE_LANGUAGES);

		cleanup();

		// Now verify logout purges qafia:draft:* keys from sessionStorage
		const logoutQc = createTestQueryClient();
		render(
			<AppProviders
				queryClient={logoutQc}
				apiClient={client}
				initialSession={session}
				skipInitialRefresh
			>
				<MemoryRouter initialEntries={["/"]}>
					<AppRoutes />
				</MemoryRouter>
			</AppProviders>,
		);

		expect(
			window.sessionStorage.getItem(
				draftStorageKey(session.user.id, undefined),
			),
		).not.toBeNull();
		const signOutButtons = screen.getAllByRole("button", { name: "Sign out" });
		fireEvent.click(signOutButtons[0] as HTMLElement);
		await waitFor(() => {
			expect(
				window.sessionStorage.getItem(
					draftStorageKey(session.user.id, undefined),
				),
			).toBeNull();
		});
	});
});
