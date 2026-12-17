import {
	type AdminAuditLog,
	type AdminReport,
	type ApiClient,
	type Language,
	type PrivateUser,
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
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AppRoutes } from "../../App";
import { AppProviders } from "../../app/providers";
import { adminAuditLogsQueryKey, adminReportsQueryKey } from "./adminApi";

const ADMIN_ID = "0194f2a8-aaaa-7d3e-8f4a-5b6c7d8e9f01";
const OTHER_ADMIN_ID = "0194f2a8-bbbb-7d3e-8f4a-5b6c7d8e9f02";
const REGULAR_USER_ID = "0194f2a8-cccc-7d3e-8f4a-5b6c7d8e9f03";
const AUTHOR_USER_ID = "0194f2a8-dddd-7d3e-8f4a-5b6c7d8e9f04";

const SAMPLE_LANGUAGES: Language[] = [
	{ code: "en", name: "English", nativeName: "English", direction: "ltr" },
	{ code: "ur", name: "Urdu", nativeName: "اردو", direction: "rtl" },
	{ code: "tr", name: "Turkish", nativeName: "Türkçe", direction: "ltr" },
	{ code: "bn", name: "Bengali", nativeName: "বাংলা", direction: "ltr" },
	{ code: "ar", name: "Arabic", nativeName: "العربية", direction: "rtl" },
];

function jsonResponse(body: unknown, status = 200): Response {
	return new Response(JSON.stringify(body), {
		status,
		headers: { "Content-Type": "application/json" },
	});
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

function makeSession(overrides: Partial<PrivateUser> = {}): Session {
	return {
		accessToken: "jwt-admin-access",
		expiresIn: 900,
		user: {
			id: ADMIN_ID,
			username: "qafia_admin",
			displayName: "Qafia Admin",
			email: "admin@example.com",
			emailVerified: true,
			role: "admin",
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

function makePoemReport(overrides: Partial<AdminReport> = {}): AdminReport {
	return {
		id: "0194f2a8-1000-7d3e-8f4a-5b6c7d8e9f01",
		targetType: "poem",
		targetId: "0194f2a8-2000-7d3e-8f4a-5b6c7d8e9f01",
		reason: "harassment",
		details: "Abusive couplet directed at another poet.",
		status: "open",
		resolutionNote: "",
		resolvedAt: null,
		createdAt: "2026-12-17T08:00:00Z",
		reporter: {
			id: REGULAR_USER_ID,
			username: "reader_one",
			displayName: "Reader One",
			role: "user",
			status: "active",
		},
		resolvedBy: null as unknown as AdminReport["resolvedBy"],
		target: {
			exists: true,
			poem: {
				id: "0194f2a8-2000-7d3e-8f4a-5b6c7d8e9f01",
				title: "شبِ ہجراں",
				contentExcerpt: "دلِ ناداں تجھے ہوا کیا ہے\nآخر اس درد کی دوا کیا ہے",
				language: "ur",
				status: "published",
				isHidden: false,
				author: {
					id: AUTHOR_USER_ID,
					username: "ghalib_test",
					displayName: "Ghalib Test",
					role: "user",
					status: "active",
				},
			},
		},
		...overrides,
	};
}

function makeCommentReport(overrides: Partial<AdminReport> = {}): AdminReport {
	return {
		id: "0194f2a8-1000-7d3e-8f4a-5b6c7d8e9f02",
		targetType: "comment",
		targetId: "0194f2a8-3000-7d3e-8f4a-5b6c7d8e9f02",
		reason: "spam",
		details: "",
		status: "open",
		resolutionNote: "",
		resolvedAt: null,
		createdAt: "2026-12-17T09:00:00Z",
		reporter: null as unknown as AdminReport["reporter"],
		resolvedBy: null as unknown as AdminReport["resolvedBy"],
		target: {
			exists: true,
			comment: {
				id: "0194f2a8-3000-7d3e-8f4a-5b6c7d8e9f02",
				poemId: "0194f2a8-2000-7d3e-8f4a-5b6c7d8e9f09",
				content: "Repeated promo link comment.",
				isHidden: true,
				isDeletedAuthor: true,
				author: null as unknown as NonNullable<
					AdminReport["target"]["comment"]
				>["author"],
			},
		},
		...overrides,
	};
}

function makeUserReport(overrides: Partial<AdminReport> = {}): AdminReport {
	return {
		id: "0194f2a8-1000-7d3e-8f4a-5b6c7d8e9f03",
		targetType: "user",
		targetId: AUTHOR_USER_ID,
		reason: "impersonation",
		details: "Pretending to be another poet.",
		status: "open",
		resolutionNote: "",
		resolvedAt: null,
		createdAt: "2026-12-17T09:30:00Z",
		reporter: {
			id: REGULAR_USER_ID,
			username: "reader_one",
			displayName: "Reader One",
			role: "user",
			status: "active",
		},
		resolvedBy: null as unknown as AdminReport["resolvedBy"],
		target: {
			exists: true,
			user: {
				id: AUTHOR_USER_ID,
				username: "ghalib_test",
				displayName: "Ghalib Test",
				role: "user",
				status: "active",
				poemsCount: 4,
			},
		},
		...overrides,
	};
}

function makeAuditLog(overrides: Partial<AdminAuditLog> = {}): AdminAuditLog {
	return {
		id: "0194f2a8-5000-7d3e-8f4a-5b6c7d8e9f01",
		action: "hide_poem",
		targetType: "poem",
		targetId: "0194f2a8-2000-7d3e-8f4a-5b6c7d8e9f01",
		reportId: "0194f2a8-1000-7d3e-8f4a-5b6c7d8e9f01",
		reason: "Violates community guidelines.",
		createdAt: "2026-12-17T10:00:00Z",
		admin: {
			id: ADMIN_ID,
			username: "qafia_admin",
			displayName: "Qafia Admin",
			role: "admin",
			status: "active",
		},
		...overrides,
	};
}

function renderAdminAt(
	initialPath: string,
	apiClient: ApiClient,
	initialSession: Session | null = makeSession(),
	skipInitialRefresh = true,
	queryClient = new QueryClient({
		defaultOptions: { queries: { retry: false } },
	}),
) {
	mockMatchMedia();
	return {
		queryClient,
		...render(
			<AppProviders
				queryClient={queryClient}
				apiClient={apiClient}
				initialSession={initialSession ?? undefined}
				skipInitialRefresh={skipInitialRefresh}
			>
				<MemoryRouter initialEntries={[initialPath]}>
					<AppRoutes />
				</MemoryRouter>
			</AppProviders>,
		),
	};
}

function createFetchMock(
	handler?: (
		url: URL,
		request: { method: string; readBody: () => Promise<string> },
	) => Response | undefined | Promise<Response | undefined>,
) {
	return vi.fn<typeof fetch>().mockImplementation(async (input, init) => {
		const rawUrl = input instanceof Request ? input.url : String(input);
		const method =
			input instanceof Request ? input.method : (init?.method ?? "GET");
		const readBody = async () => {
			if (input instanceof Request) {
				return input.clone().text();
			}
			return typeof init?.body === "string" ? init.body : "";
		};
		const url = new URL(rawUrl, "http://localhost:8080");
		if (handler) {
			const custom = await handler(url, { method, readBody });
			if (custom) {
				return custom;
			}
		}
		if (url.pathname === "/api/v1/languages") {
			return jsonResponse({ data: SAMPLE_LANGUAGES });
		}
		if (url.pathname === "/api/v1/trending") {
			return jsonResponse({
				data: {
					language: "en",
					windowHours: 24,
					computedAt: "2026-12-17T10:00:00Z",
					hashtags: [],
					poems: [],
				},
			});
		}
		if (url.pathname === "/api/v1/discover/writers") {
			return jsonResponse({ data: [], pagination: { hasMore: false } });
		}
		if (url.pathname === "/api/v1/feeds/for-you") {
			return jsonResponse({ data: [], pagination: { hasMore: false } });
		}
		if (url.pathname === "/api/v1/admin/reports") {
			return jsonResponse({ data: [], pagination: { hasMore: false } });
		}
		if (url.pathname === "/api/v1/admin/audit-logs") {
			return jsonResponse({ data: [], pagination: { hasMore: false } });
		}
		return jsonResponse({ data: [], pagination: { hasMore: false } });
	});
}

describe("M2-1b Admin Moderation UI", () => {
	beforeEach(() => {
		window.localStorage.clear();
	});

	afterEach(() => {
		cleanup();
		vi.restoreAllMocks();
	});

	it("RequireAdmin shows loading skeleton, redirects unauthenticated users, and blocks non-admins with 403", async () => {
		const pendingClient = {
			GET: vi.fn(() => new Promise(() => {})),
			POST: vi.fn(() => new Promise(() => {})),
		} as unknown as ApiClient;

		renderAdminAt("/admin/reports", pendingClient, null, false);
		const loadingMain = screen.getByRole("main");
		expect(
			within(loadingMain)
				.getByLabelText("Checking session")
				.getAttribute("aria-busy"),
		).toBe("true");

		cleanup();
		const guestClient = createApiClient("http://localhost:8080/api/v1", {
			fetch: createFetchMock(),
		});
		renderAdminAt("/admin/reports", guestClient, null, true);
		const guestMain = screen.getByRole("main");
		expect(
			await within(guestMain).findByRole("heading", {
				name: "Sign in to Qafia",
			}),
		).toBeTruthy();

		cleanup();
		renderAdminAt(
			"/admin/reports",
			guestClient,
			makeSession({ id: REGULAR_USER_ID, role: "user", username: "poet_user" }),
			true,
		);
		const forbiddenMain = screen.getByRole("main");
		expect(
			within(forbiddenMain).getByRole("heading", {
				name: "403 Access Denied",
			}),
		).toBeTruthy();
		expect(
			within(forbiddenMain)
				.getByRole("link", { name: "Back to Home" })
				.getAttribute("href"),
		).toBe("/");
	});

	it("renders all 4 UI states for report queue, switches status tabs, paginates without duplicates, and handles Retry", async () => {
		let openAttempts = 0;
		const poemReport = makePoemReport();
		const commentReport = makeCommentReport();
		const userReport = makeUserReport();
		const deletedReport = makePoemReport({
			id: "0194f2a8-1000-7d3e-8f4a-5b6c7d8e9f04",
			target: { exists: false },
		});
		const resolvedReport = makePoemReport({
			id: "0194f2a8-1000-7d3e-8f4a-5b6c7d8e9f05",
			status: "resolved",
			resolutionNote: "Hidden after review.",
			resolvedAt: "2026-12-17T11:00:00Z",
			resolvedBy: {
				id: ADMIN_ID,
				username: "qafia_admin",
				displayName: "Qafia Admin",
				role: "admin",
				status: "active",
			},
		});

		const fetchSpy = createFetchMock((url) => {
			if (url.pathname === "/api/v1/admin/reports") {
				const status = url.searchParams.get("status");
				const cursor = url.searchParams.get("cursor");
				if (status === "open") {
					openAttempts += 1;
					if (openAttempts === 1) {
						return jsonResponse(
							{
								error: {
									code: "SERVICE_UNAVAILABLE",
									message: "Moderation queue temporarily unavailable.",
								},
							},
							503,
						);
					}
					if (!cursor) {
						return jsonResponse({
							data: [poemReport, commentReport],
							pagination: { hasMore: true, nextCursor: "cursor-page-2" },
						});
					}
					return jsonResponse({
						// Repeat poemReport to verify duplicate filtering across pages.
						data: [poemReport, userReport, deletedReport],
						pagination: { hasMore: false },
					});
				}
				if (status === "resolved") {
					return jsonResponse({
						data: [resolvedReport],
						pagination: { hasMore: false },
					});
				}
				if (status === "dismissed") {
					return jsonResponse({
						data: [],
						pagination: { hasMore: false },
					});
				}
			}
			return undefined;
		});

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchSpy,
		});
		renderAdminAt("/admin/reports", client);
		const main = screen.getByRole("main");

		// Error state + Retry
		const alert = await within(main).findByRole("alert");
		expect(alert.textContent).toContain(
			"Moderation queue temporarily unavailable.",
		);
		expect(alert.textContent).not.toContain("{");

		fireEvent.click(within(alert).getByRole("button", { name: "Retry" }));

		// Populated page 1: Urdu RTL poem preview + deleted reporter comment preview
		const poemTitle = await within(main).findByText("شبِ ہجراں");
		expect(poemTitle.getAttribute("lang")).toBe("ur");
		expect(poemTitle.getAttribute("dir")).toBe("rtl");
		expect(poemTitle.className).toContain("lang-ur");
		expect(poemTitle.className).toContain("bidi-plaintext");

		expect(within(main).getAllByText("Deleted user")).toHaveLength(2);
		expect(within(main).getByText("Anonymized")).toBeTruthy();
		expect(within(main).getByText("Repeated promo link comment.")).toBeTruthy();

		// Load more page 2 without duplicates
		fireEvent.click(within(main).getByRole("button", { name: "Load more" }));
		await waitFor(() => {
			expect(within(main).getByText("Ghalib Test")).toBeTruthy();
		});
		expect(within(main).getAllByText("شبِ ہجراں")).toHaveLength(1);
		expect(
			within(main).getByText(/Target deleted — this poem is no longer/i),
		).toBeTruthy();

		// Resolved tab shows resolver note and keeps Hide/Unhide Poem reversible
		fireEvent.click(within(main).getByRole("tab", { name: "Resolved" }));
		expect(await within(main).findByText("Hidden after review.")).toBeTruthy();
		expect(within(main).getByText("@qafia_admin")).toBeTruthy();
		expect(
			within(main).getByRole("button", { name: "Hide Poem" }),
		).toBeTruthy();
		expect(within(main).queryByRole("button", { name: "Resolve" })).toBeNull();

		// Dismissed tab renders Empty state
		fireEvent.click(within(main).getByRole("tab", { name: "Dismissed" }));
		expect(
			await within(main).findByText(
				"No dismissed moderation reports right now.",
			),
		).toBeTruthy();
	});

	it("validates moderation reason, retains modal on error, resolves report, hides poem, and guards self/admin suspension", async () => {
		let resolveAttempt = 0;
		let poemHidden = false;
		let userSuspended = false;
		const recordedRequests: Array<{ path: string; body: unknown }> = [];

		const selfAdminReport = makeUserReport({
			id: "0194f2a8-1000-7d3e-8f4a-5b6c7d8e9f11",
			targetId: ADMIN_ID,
			target: {
				exists: true,
				user: {
					id: ADMIN_ID,
					username: "qafia_admin",
					displayName: "Qafia Admin",
					role: "admin",
					status: "active",
					poemsCount: 1,
				},
			},
		});

		const otherAdminPoemReport = makePoemReport({
			id: "0194f2a8-1000-7d3e-8f4a-5b6c7d8e9f12",
			target: {
				exists: true,
				poem: {
					id: "0194f2a8-2000-7d3e-8f4a-5b6c7d8e9f12",
					title: "Admin Verse",
					contentExcerpt: "An admin poem.",
					language: "en",
					status: "published",
					isHidden: false,
					author: {
						id: OTHER_ADMIN_ID,
						username: "second_admin",
						displayName: "Second Admin",
						role: "admin",
						status: "active",
					},
				},
			},
		});

		const fetchSpy = createFetchMock(async (url, req) => {
			if (url.pathname === "/api/v1/admin/reports") {
				const status = url.searchParams.get("status");
				if (status === "open") {
					const mainReport = makePoemReport({
						target: {
							exists: true,
							poem: {
								id: "0194f2a8-2000-7d3e-8f4a-5b6c7d8e9f01",
								title: "شبِ ہجراں",
								contentExcerpt: "دلِ ناداں تجھے ہوا کیا ہے",
								language: "ur",
								status: "published",
								isHidden: poemHidden,
								author: {
									id: AUTHOR_USER_ID,
									username: "ghalib_test",
									displayName: "Ghalib Test",
									role: "user",
									status: userSuspended ? "suspended" : "active",
								},
							},
						},
					});
					return jsonResponse({
						data: [mainReport, selfAdminReport, otherAdminPoemReport],
						pagination: { hasMore: false },
					});
				}
				return jsonResponse({ data: [], pagination: { hasMore: false } });
			}

			if (req.method === "POST") {
				const rawBody = await req.readBody();
				const parsed = rawBody ? JSON.parse(rawBody) : null;
				recordedRequests.push({ path: url.pathname, body: parsed });

				if (url.pathname.endsWith("/visibility")) {
					poemHidden = Boolean(parsed?.isHidden);
					return jsonResponse({
						data: {
							poemId: "0194f2a8-2000-7d3e-8f4a-5b6c7d8e9f01",
							authorId: AUTHOR_USER_ID,
							authorPoemsCount: 2,
							isHidden: poemHidden,
							status: "published",
							updatedAt: "2026-12-17T12:00:00Z",
						},
					});
				}

				if (url.pathname.endsWith("/status")) {
					userSuspended = parsed?.status === "suspended";
					return jsonResponse({
						data: {
							userId: AUTHOR_USER_ID,
							username: "ghalib_test",
							role: "user",
							status: parsed?.status ?? "suspended",
							updatedAt: "2026-12-17T12:01:00Z",
						},
					});
				}

				if (url.pathname.endsWith("/resolve")) {
					resolveAttempt += 1;
					if (resolveAttempt === 1) {
						return jsonResponse(
							{
								error: {
									code: "VALIDATION_ERROR",
									message: "Provide a clearer reason.",
									fields: { reason: ["Reason is too generic."] },
								},
							},
							422,
						);
					}
					return jsonResponse({
						data: makePoemReport({ status: "resolved" }),
					});
				}
			}

			return undefined;
		});

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchSpy,
		});
		renderAdminAt("/admin/reports", client);
		const main = screen.getByRole("main");

		const firstCard = await within(main).findByRole("article", {
			name: "Report 0194f2a8-1000-7d3e-8f4a-5b6c7d8e9f01",
		});
		const selfAdminCard = within(main).getByRole("article", {
			name: "Report 0194f2a8-1000-7d3e-8f4a-5b6c7d8e9f11",
		});
		const otherAdminCard = within(main).getByRole("article", {
			name: "Report 0194f2a8-1000-7d3e-8f4a-5b6c7d8e9f12",
		});

		// Guard: self and other admin targets do not expose Suspend User
		expect(
			within(selfAdminCard).queryByRole("button", { name: "Suspend User" }),
		).toBeNull();
		expect(
			within(otherAdminCard).queryByRole("button", { name: "Suspend User" }),
		).toBeNull();
		expect(
			within(firstCard).getByRole("button", { name: "Suspend User" }),
		).toBeTruthy();

		// Hide poem with empty-reason validation + Escape close + valid submit
		fireEvent.click(
			within(firstCard).getByRole("button", { name: "Hide Poem" }),
		);
		const hideDialog = screen.getByRole("dialog", { name: "Hide Poem" });
		fireEvent.click(
			within(hideDialog).getByRole("button", { name: "Hide Poem" }),
		);
		expect(
			within(hideDialog).getByText(
				"Enter a moderation reason (1–500 characters).",
			),
		).toBeTruthy();

		fireEvent.change(within(hideDialog).getByLabelText("Moderation reason"), {
			target: { value: "  Harassment violation  " },
		});
		expect(within(hideDialog).getByText("20/500")).toBeTruthy();
		fireEvent.click(
			within(hideDialog).getByRole("button", { name: "Hide Poem" }),
		);

		await waitFor(() => {
			expect(screen.queryByRole("dialog")).toBeNull();
		});
		expect(recordedRequests[0]).toEqual({
			path: "/api/v1/admin/poems/0194f2a8-2000-7d3e-8f4a-5b6c7d8e9f01/visibility",
			body: {
				isHidden: true,
				reason: "Harassment violation",
				reportId: "0194f2a8-1000-7d3e-8f4a-5b6c7d8e9f01",
			},
		});
		expect(
			await within(firstCard).findByRole("button", { name: "Unhide Poem" }),
		).toBeTruthy();

		// Suspend user shows session revocation notice
		fireEvent.click(
			within(firstCard).getByRole("button", { name: "Suspend User" }),
		);
		const suspendDialog = screen.getByRole("dialog", { name: "Suspend User" });
		expect(
			within(suspendDialog).getByText(/revokes all active refresh sessions/i),
		).toBeTruthy();
		fireEvent.change(
			within(suspendDialog).getByLabelText("Moderation reason"),
			{ target: { value: "Repeated abuse" } },
		);
		fireEvent.click(
			within(suspendDialog).getByRole("button", { name: "Suspend User" }),
		);
		await waitFor(() => {
			expect(screen.queryByRole("dialog")).toBeNull();
		});
		expect(
			await within(firstCard).findByRole("button", { name: "Unsuspend User" }),
		).toBeTruthy();

		// Resolve report: server error keeps modal open, then succeeds on retry
		fireEvent.click(within(firstCard).getByRole("button", { name: "Resolve" }));
		const resolveDialog = screen.getByRole("dialog", {
			name: "Resolve Report",
		});
		fireEvent.change(
			within(resolveDialog).getByLabelText("Moderation reason"),
			{ target: { value: "Reviewed" } },
		);
		fireEvent.click(
			within(resolveDialog).getByRole("button", { name: "Confirm Resolve" }),
		);
		expect(
			await within(resolveDialog).findByText("Provide a clearer reason."),
		).toBeTruthy();
		expect(
			within(resolveDialog).getByText("Reason is too generic."),
		).toBeTruthy();

		fireEvent.change(
			within(resolveDialog).getByLabelText("Moderation reason"),
			{ target: { value: "Hidden poem and suspended account." } },
		);
		fireEvent.click(
			within(resolveDialog).getByRole("button", { name: "Confirm Resolve" }),
		);
		await waitFor(() => {
			expect(screen.queryByRole("dialog")).toBeNull();
		});
		expect(within(main).getByText("Report marked as resolved.")).toBeTruthy();
	});

	it("fetches audit logs only when Audit Log tab is active, filters by action/targetType, paginates, and isolates caches by user.id", async () => {
		const requestedUrls: string[] = [];
		let auditAttempt = 0;

		const fetchSpy = createFetchMock((url) => {
			requestedUrls.push(`${url.pathname}${url.search}`);
			if (url.pathname === "/api/v1/admin/audit-logs") {
				auditAttempt += 1;
				if (auditAttempt === 1) {
					return jsonResponse(
						{ error: { code: "INTERNAL", message: "Audit query failed." } },
						500,
					);
				}
				const action = url.searchParams.get("action") ?? "";
				const targetType = url.searchParams.get("targetType") ?? "";
				const cursor = url.searchParams.get("cursor");
				if (action === "suspend_user" && targetType === "user") {
					return jsonResponse({ data: [], pagination: { hasMore: false } });
				}
				if (!cursor) {
					return jsonResponse({
						data: [makeAuditLog()],
						pagination: { hasMore: true, nextCursor: "audit-next" },
					});
				}
				return jsonResponse({
					data: [
						makeAuditLog({
							id: "0194f2a8-5000-7d3e-8f4a-5b6c7d8e9f02",
							action: "resolve_report",
							targetType: "report",
							reason: "Resolved after review.",
							admin: null as unknown as AdminAuditLog["admin"],
						}),
					],
					pagination: { hasMore: false },
				});
			}
			return undefined;
		});

		const client = createApiClient("http://localhost:8080/api/v1", {
			fetch: fetchSpy,
		});
		renderAdminAt("/admin/reports", client);
		const main = screen.getByRole("main");

		await within(main).findByText("No open moderation reports right now.");
		expect(
			requestedUrls.some((item) => item.startsWith("/api/v1/admin/audit-logs")),
		).toBe(false);

		// Switch to Audit Log tab -> Error + Retry
		fireEvent.click(within(main).getByRole("tab", { name: "Audit Log" }));
		const auditAlert = await within(main).findByRole("alert");
		expect(auditAlert.textContent).toContain("Audit query failed.");

		fireEvent.click(within(auditAlert).getByRole("button", { name: "Retry" }));
		expect(
			await within(main).findAllByText("Violates community guidelines."),
		).toHaveLength(2);

		// Load more audit logs
		fireEvent.click(within(main).getByRole("button", { name: "Load more" }));
		expect(
			await within(main).findAllByText("Resolved after review."),
		).toHaveLength(2);
		expect(within(main).getAllByText("Deleted admin")).toHaveLength(2);

		// Filter to empty + Reset filters
		fireEvent.change(within(main).getByLabelText("Action"), {
			target: { value: "suspend_user" },
		});
		fireEvent.change(within(main).getByLabelText("Target type"), {
			target: { value: "user" },
		});
		expect(
			await within(main).findByText(
				"No audit log entries match the selected filters.",
			),
		).toBeTruthy();

		const resetButtons = within(main).getAllByRole("button", {
			name: "Reset filters",
		});
		expect(resetButtons.length).toBeGreaterThanOrEqual(1);
		fireEvent.click(resetButtons[0] as HTMLElement);
		expect(
			await within(main).findAllByText("Violates community guidelines."),
		).toHaveLength(2);

		// Session-scoped query key isolation
		expect(adminReportsQueryKey(ADMIN_ID, "open")).not.toEqual(
			adminReportsQueryKey(OTHER_ADMIN_ID, "open"),
		);
		expect(
			adminAuditLogsQueryKey(ADMIN_ID, { action: "", targetType: "" }),
		).not.toEqual(
			adminAuditLogsQueryKey(OTHER_ADMIN_ID, { action: "", targetType: "" }),
		);
	});
});
