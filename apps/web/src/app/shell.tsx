import { extractApiErrorMessage } from "@qafia/api-client";
import { useEffect, useState } from "react";
import { Link, NavLink, Outlet } from "react-router";
import { useLanguagesQuery } from "../features/auth/AuthPrimitives";
import { UserAvatar } from "../features/profile/UserAvatar";
import { useAuth } from "./auth";
import { type ThemePreference, useApiClient, useTheme } from "./providers";

const THEME_OPTIONS: readonly { value: ThemePreference; label: string }[] = [
	{ value: "light", label: "Light" },
	{ value: "dark", label: "Dark" },
	{ value: "system", label: "System" },
];

const NEXT_THEME: Record<ThemePreference, ThemePreference> = {
	system: "light",
	light: "dark",
	dark: "system",
};

function navLinkClass({ isActive }: { isActive: boolean }): string {
	return [
		"inline-flex items-center justify-between rounded-lg px-3 py-2 text-sm font-medium transition-colors",
		isActive
			? "bg-subtle text-accent"
			: "text-muted hover:bg-subtle hover:text-ink",
	].join(" ");
}

function disabledNavSlotClass(): string {
	return "inline-flex cursor-not-allowed items-center justify-between rounded-lg px-3 py-2 text-sm font-medium text-muted opacity-65";
}

function mobileNavLinkClass({ isActive }: { isActive: boolean }): string {
	return [
		"inline-flex min-h-11 min-w-11 flex-1 flex-col items-center justify-center rounded-lg px-2 py-1.5 text-xs font-medium transition-colors",
		isActive
			? "bg-subtle text-accent"
			: "text-muted hover:bg-subtle hover:text-ink",
	].join(" ");
}

type ResendState = "idle" | "sending" | "sent" | "alreadyVerified" | "error";

function UnverifiedEmailBanner() {
	const apiClient = useApiClient();
	const { status, user, refreshUser } = useAuth();
	const [resendState, setResendState] = useState<ResendState>("idle");
	const [errorMessage, setErrorMessage] = useState<string | null>(null);

	const userId = user?.id;
	useEffect(() => {
		if (userId === undefined) {
			setResendState("idle");
			setErrorMessage(null);
			return;
		}
		setResendState("idle");
		setErrorMessage(null);
	}, [userId]);

	if (status !== "authenticated" || !user || user.emailVerified) {
		return null;
	}

	async function handleResend() {
		setResendState("sending");
		setErrorMessage(null);
		try {
			const result = await apiClient.POST("/api/v1/auth/resend-verification");
			if (result.error !== undefined) {
				setResendState("error");
				setErrorMessage(
					extractApiErrorMessage(
						result.error,
						"Unable to resend verification email. Please try again.",
					),
				);
				return;
			}
			if (result.data?.data?.alreadyVerified) {
				setResendState("alreadyVerified");
				await refreshUser();
				return;
			}
			if (result.data?.data?.sent) {
				setResendState("sent");
				return;
			}
			setResendState("error");
			setErrorMessage("Unable to resend verification email. Please try again.");
		} catch (err) {
			setResendState("error");
			setErrorMessage(
				extractApiErrorMessage(
					err,
					"Unable to resend verification email. Please try again.",
				),
			);
		}
	}

	return (
		<aside
			aria-label="Email verification required"
			className="border-b border-warning/30 bg-surface px-4 py-2.5 text-ink"
		>
			<div className="mx-auto flex w-full max-w-[1260px] flex-wrap items-center justify-between gap-3">
				<div className="flex min-w-0 items-start gap-2.5">
					<svg
						aria-hidden="true"
						viewBox="0 0 20 20"
						fill="currentColor"
						className="mt-0.5 h-4 w-4 shrink-0 text-warning"
					>
						<path
							fillRule="evenodd"
							d="M8.485 2.495c.673-1.167 2.357-1.167 3.03 0l6.28 10.875c.673 1.167-.17 2.625-1.516 2.625H3.72c-1.347 0-2.189-1.458-1.515-2.625L8.485 2.495zM10 6a.75.75 0 01.75.75v3.5a.75.75 0 01-1.5 0v-3.5A.75.75 0 0110 6zm0 9a1 1 0 100-2 1 1 0 000 2z"
							clipRule="evenodd"
						/>
					</svg>
					<div className="min-w-0 text-xs leading-relaxed">
						<span className="font-semibold text-warning">
							Verify your email:
						</span>{" "}
						<span className="text-muted">
							Confirm <span className="font-medium text-ink">{user.email}</span>{" "}
							to publish poems and interact.
						</span>
						{resendState === "sent" && (
							<output className="mt-1 block font-medium text-success">
								Verification email sent. Check your inbox.
							</output>
						)}
						{resendState === "alreadyVerified" && (
							<output className="mt-1 block font-medium text-success">
								Your email is already verified.
							</output>
						)}
						{resendState === "error" && errorMessage && (
							<p role="alert" className="mt-1 font-medium text-danger">
								{errorMessage}
							</p>
						)}
					</div>
				</div>

				<button
					type="button"
					onClick={() => void handleResend()}
					disabled={resendState === "sending"}
					className="inline-flex min-h-11 shrink-0 items-center rounded-lg border border-warning/40 bg-subtle px-3 py-1.5 text-xs font-medium text-ink transition-colors hover:border-warning disabled:opacity-60"
				>
					{resendState === "sending"
						? "Sending..."
						: "Resend verification email"}
				</button>
			</div>
		</aside>
	);
}

export function AppShell() {
	const apiClient = useApiClient();
	const { theme, setTheme } = useTheme();
	const { status, user, updateUser, logout } = useAuth();
	const { data: languages } = useLanguagesQuery();
	const nextTheme = NEXT_THEME[theme];

	async function handleThemeSelect(target: ThemePreference) {
		const previous = theme;
		setTheme(target);
		if (status !== "authenticated" || typeof apiClient.PATCH !== "function") {
			return;
		}
		try {
			const result = await apiClient.PATCH("/api/v1/users/me", {
				body: { theme: target },
			});
			if (result.data?.data) {
				updateUser(result.data.data);
				return;
			}
			if (result.error !== undefined) {
				setTheme(previous);
			}
		} catch {
			setTheme(previous);
		}
	}

	const profilePath =
		status === "authenticated" && user ? `/u/${user.username}` : "/login";

	return (
		<div className="min-h-screen bg-canvas text-ink">
			<div className="sticky top-0 z-20">
				<header className="flex flex-wrap items-center justify-between gap-2 border-b border-hairline bg-surface/95 px-4 py-2 backdrop-blur lg:hidden">
					<Link
						to="/"
						className="inline-flex min-h-11 items-center font-display text-xl font-semibold tracking-tight text-ink"
					>
						Qafia
					</Link>
					<div className="flex flex-wrap items-center justify-end gap-1.5">
						{status === "loading" ? (
							<div
								aria-label="Checking session"
								aria-busy="true"
								className="h-11 w-24 animate-pulse rounded-lg bg-subtle"
							/>
						) : status === "authenticated" && user ? (
							<>
								<Link
									to={`/u/${user.username}`}
									aria-label={`Profile for @${user.username}`}
									className="inline-flex min-h-11 min-w-11 max-w-[136px] items-center gap-1.5 rounded-lg border border-hairline bg-subtle px-2.5 text-xs font-medium text-ink transition-colors hover:border-accent"
								>
									<UserAvatar
										avatarUrl={user.avatarUrl}
										displayName={user.displayName}
										username={user.username}
										sizeClass="h-6 w-6"
										textClass="text-[10px]"
									/>
									<span className="truncate">@{user.username}</span>
								</Link>
								<Link
									to="/settings"
									className="inline-flex min-h-11 min-w-11 items-center justify-center rounded-lg border border-hairline bg-surface px-2.5 text-xs font-medium text-ink transition-colors hover:border-accent"
								>
									Settings
								</Link>
								<button
									type="button"
									onClick={() => void logout()}
									className="inline-flex min-h-11 min-w-11 items-center justify-center rounded-lg border border-hairline bg-surface px-2.5 text-xs font-medium text-ink transition-colors hover:border-accent"
								>
									Sign out
								</button>
							</>
						) : (
							<>
								<Link
									to="/login"
									className="inline-flex min-h-11 min-w-11 items-center justify-center rounded-lg border border-hairline bg-surface px-3 text-xs font-medium text-ink transition-colors hover:border-accent"
								>
									Sign in
								</Link>
								<Link
									to="/register"
									className="inline-flex min-h-11 min-w-11 items-center justify-center rounded-lg bg-accent px-3 text-xs font-medium text-surface transition-opacity hover:opacity-90"
								>
									Join
								</Link>
							</>
						)}
						<button
							type="button"
							onClick={() => void handleThemeSelect(nextTheme)}
							aria-label={`Switch theme (current: ${theme})`}
							className="inline-flex min-h-11 min-w-11 items-center justify-center rounded-lg border border-hairline bg-subtle px-2.5 text-xs font-medium capitalize text-ink transition-colors hover:border-accent"
						>
							{theme}
						</button>
					</div>
				</header>
				<UnverifiedEmailBanner />
			</div>

			<div className="mx-auto flex w-full max-w-[1260px] justify-center gap-8 px-4 pb-24 pt-6 lg:px-8 lg:pb-12 lg:pt-10">
				<aside className="hidden lg:block lg:w-[220px] lg:shrink-0">
					<div className="sticky top-10 flex flex-col gap-6">
						<div className="border-b border-hairline pb-4">
							<Link
								to="/"
								className="font-display text-2xl font-semibold tracking-tight text-ink"
							>
								Qafia
							</Link>
							<p className="mt-1 text-xs text-muted">
								Multilingual poetry sanctuary
							</p>
						</div>

						<nav
							aria-label="Primary navigation"
							className="flex flex-col gap-1"
						>
							<NavLink to="/" end className={navLinkClass}>
								<span>Home</span>
							</NavLink>

							<span aria-disabled="true" className={disabledNavSlotClass()}>
								<span>Explore</span>
								<span className="rounded-full border border-hairline bg-subtle px-2 py-0.5 text-[10px] font-medium uppercase tracking-wide text-muted">
									Soon
								</span>
							</span>

							<NavLink to="/write" className={navLinkClass}>
								<span>Write</span>
							</NavLink>

							<span aria-disabled="true" className={disabledNavSlotClass()}>
								<span>Notifications</span>
								<span className="rounded-full border border-hairline bg-subtle px-2 py-0.5 text-[10px] font-medium uppercase tracking-wide text-muted">
									Soon
								</span>
							</span>

							{status === "authenticated" && user && (
								<>
									<NavLink to={`/u/${user.username}`} className={navLinkClass}>
										<span>Profile</span>
									</NavLink>
									<NavLink to="/settings" className={navLinkClass}>
										<span>Settings</span>
									</NavLink>
									{user.role === "admin" && (
										<span
											aria-disabled="true"
											className={disabledNavSlotClass()}
										>
											<span>Admin</span>
											<span className="rounded-full border border-hairline bg-subtle px-2 py-0.5 text-[10px] font-medium uppercase tracking-wide text-muted">
												Soon
											</span>
										</span>
									)}
								</>
							)}

							{status === "unauthenticated" && (
								<>
									<NavLink to="/login" className={navLinkClass}>
										<span>Sign in</span>
									</NavLink>
									<NavLink to="/register" className={navLinkClass}>
										<span>Join</span>
									</NavLink>
								</>
							)}
						</nav>

						{status === "loading" ? (
							<div
								aria-label="Checking session"
								aria-busy="true"
								className="h-20 animate-pulse rounded-xl border border-hairline bg-subtle"
							/>
						) : status === "authenticated" && user ? (
							<div className="rounded-xl border border-hairline bg-surface p-3.5">
								<div className="flex items-center gap-2.5">
									<UserAvatar
										avatarUrl={user.avatarUrl}
										displayName={user.displayName}
										username={user.username}
										sizeClass="h-10 w-10"
									/>
									<div className="min-w-0">
										<p className="truncate text-sm font-semibold text-ink">
											{user.displayName}
										</p>
										<p className="truncate text-xs text-muted">
											@{user.username}
										</p>
									</div>
								</div>
								{!user.emailVerified && (
									<p className="mt-2.5 inline-flex items-center gap-1 rounded-full border border-warning/30 bg-subtle px-2 py-0.5 text-xs font-medium text-warning">
										Unverified email
									</p>
								)}
								<button
									type="button"
									onClick={() => void logout()}
									className="mt-3 inline-flex w-full items-center justify-center rounded-lg border border-hairline bg-subtle px-3 py-2 text-xs font-medium text-ink transition-colors hover:border-accent"
								>
									Sign out
								</button>
							</div>
						) : null}
					</div>
				</aside>

				<main id="main-content" className="w-full max-w-[680px] min-w-0">
					<Outlet />
				</main>

				<aside
					aria-label="Reading preferences and legal links"
					className="hidden lg:block lg:w-[300px] lg:shrink-0"
				>
					<div className="sticky top-10 flex flex-col gap-5">
						<section className="rounded-xl border border-hairline bg-surface p-4">
							<div className="flex items-center justify-between gap-2">
								<h2 className="text-xs font-semibold uppercase tracking-wider text-muted">
									Quick search
								</h2>
								<span className="rounded-full border border-hairline bg-subtle px-2 py-0.5 text-[10px] font-medium uppercase tracking-wide text-muted">
									Soon
								</span>
							</div>
							<input
								id="quick-search-coming-soon"
								name="quickSearch"
								type="search"
								disabled
								aria-label="Search poems and poets (coming soon)"
								placeholder="Search poems & poets..."
								className="mt-3 w-full cursor-not-allowed rounded-lg border border-hairline bg-subtle px-3 py-2 text-xs text-muted placeholder:text-muted opacity-70"
							/>
						</section>

						{languages && languages.length > 0 && (
							<section className="rounded-xl border border-hairline bg-surface p-4">
								<h2 className="text-xs font-semibold uppercase tracking-wider text-muted">
									Active languages
								</h2>
								<ul className="mt-3 flex flex-wrap gap-1.5">
									{languages.map((lang) => (
										<li
											key={lang.code}
											lang={lang.code}
											dir={lang.direction}
											className="bidi-plaintext inline-flex items-center gap-1.5 rounded-full border border-hairline bg-subtle px-2.5 py-1 text-xs text-ink"
										>
											<span className="font-medium">{lang.nativeName}</span>
											<span className="font-mono text-[10px] uppercase text-muted">
												{lang.code}
											</span>
										</li>
									))}
								</ul>
							</section>
						)}

						<section className="rounded-xl border border-hairline bg-surface p-4">
							<div className="flex items-center justify-between gap-2">
								<h2 className="text-xs font-semibold uppercase tracking-wider text-muted">
									Trending &amp; Writers
								</h2>
								<span className="rounded-full border border-hairline bg-subtle px-2 py-0.5 text-[10px] font-medium uppercase tracking-wide text-muted">
									Soon
								</span>
							</div>
							<p className="mt-2 text-xs leading-relaxed text-muted">
								24h trending hashtags and suggested multilingual poets will
								appear here once poem feeds launch.
							</p>
						</section>

						<section className="rounded-xl border border-hairline bg-surface p-4">
							<h2 className="text-xs font-semibold uppercase tracking-wider text-muted">
								Appearance
							</h2>
							<fieldset
								aria-label="Theme preference"
								className="mt-3 grid grid-cols-3 gap-1.5 rounded-lg border-0 bg-subtle p-1"
							>
								{THEME_OPTIONS.map((option) => {
									const active = theme === option.value;
									return (
										<button
											key={option.value}
											type="button"
											onClick={() => void handleThemeSelect(option.value)}
											aria-pressed={active}
											className={[
												"rounded-md px-2.5 py-1.5 text-xs font-medium transition-colors",
												active
													? "bg-surface text-accent shadow-xs"
													: "text-muted hover:text-ink",
											].join(" ")}
										>
											{option.label}
										</button>
									);
								})}
							</fieldset>
						</section>

						<footer className="rounded-xl border border-hairline bg-surface p-4 text-xs text-muted">
							<p className="leading-relaxed">
								Poets retain copyright over every verse published on Qafia.
							</p>
							<div className="mt-3 flex flex-wrap items-center gap-4">
								<Link
									to="/terms"
									className="font-medium text-ink underline decoration-hairline underline-offset-4 hover:text-accent"
								>
									Terms
								</Link>
								<Link
									to="/privacy"
									className="font-medium text-ink underline decoration-hairline underline-offset-4 hover:text-accent"
								>
									Privacy
								</Link>
							</div>
						</footer>
					</div>
				</aside>
			</div>

			<nav
				aria-label="Mobile navigation"
				className="fixed inset-x-0 bottom-0 z-20 flex items-center gap-1 border-t border-hairline bg-surface/95 px-2 py-1.5 backdrop-blur lg:hidden"
			>
				<NavLink to="/" end className={mobileNavLinkClass}>
					<span>Home</span>
				</NavLink>
				<span
					aria-disabled="true"
					className="inline-flex min-h-11 min-w-11 flex-1 cursor-not-allowed flex-col items-center justify-center rounded-lg px-2 py-1 text-xs font-medium text-muted opacity-65"
				>
					<span>Explore</span>
					<span className="text-[10px] uppercase tracking-wide">Soon</span>
				</span>
				<NavLink to="/write" className={mobileNavLinkClass}>
					<span>Write</span>
				</NavLink>
				<NavLink to={profilePath} className={mobileNavLinkClass}>
					<span>Profile</span>
				</NavLink>
			</nav>
		</div>
	);
}
