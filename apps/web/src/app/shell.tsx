import { Link, NavLink, Outlet } from "react-router";
import { type ThemePreference, useTheme } from "./providers";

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
		"inline-flex items-center rounded-lg px-3 py-2 text-sm font-medium transition-colors",
		isActive
			? "bg-subtle text-accent"
			: "text-muted hover:bg-subtle hover:text-ink",
	].join(" ");
}

function mobileNavLinkClass({ isActive }: { isActive: boolean }): string {
	return [
		"inline-flex min-h-11 min-w-11 flex-1 items-center justify-center rounded-lg px-3 py-2 text-xs font-medium transition-colors",
		isActive
			? "bg-subtle text-accent"
			: "text-muted hover:bg-subtle hover:text-ink",
	].join(" ");
}

export function AppShell() {
	const { theme, setTheme } = useTheme();
	const nextTheme = NEXT_THEME[theme];

	return (
		<div className="min-h-screen bg-canvas text-ink">
			<header className="sticky top-0 z-20 flex items-center justify-between border-b border-hairline bg-surface/95 px-4 py-2 backdrop-blur lg:hidden">
				<Link
					to="/"
					className="inline-flex min-h-11 items-center font-display text-xl font-semibold tracking-tight text-ink"
				>
					Qafia
				</Link>
				<button
					type="button"
					onClick={() => setTheme(nextTheme)}
					aria-label={`Switch theme (current: ${theme})`}
					className="inline-flex min-h-11 min-w-11 items-center justify-center rounded-lg border border-hairline bg-subtle px-3 text-xs font-medium capitalize text-ink transition-colors hover:border-accent"
				>
					{theme}
				</button>
			</header>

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
								Home
							</NavLink>
						</nav>
					</div>
				</aside>

				<main id="main-content" className="w-full max-w-[680px] min-w-0">
					<Outlet />
				</main>

				<aside
					aria-label="Reading preferences and legal links"
					className="hidden lg:block lg:w-[300px] lg:shrink-0"
				>
					<div className="sticky top-10 flex flex-col gap-6">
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
											onClick={() => setTheme(option.value)}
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
				className="fixed inset-x-0 bottom-0 z-20 flex items-center gap-2 border-t border-hairline bg-surface/95 px-3 py-1.5 backdrop-blur lg:hidden"
			>
				<NavLink to="/" end className={mobileNavLinkClass}>
					Home
				</NavLink>
				<NavLink to="/terms" className={mobileNavLinkClass}>
					Terms
				</NavLink>
				<NavLink to="/privacy" className={mobileNavLinkClass}>
					Privacy
				</NavLink>
			</nav>
		</div>
	);
}
