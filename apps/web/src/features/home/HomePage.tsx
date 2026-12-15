import { type Language, extractApiErrorMessage } from "@qafia/api-client";
import { useQuery } from "@tanstack/react-query";
import { useApiClient } from "../../app/providers";

const SKELETON_KEYS = ["sk-1", "sk-2", "sk-3", "sk-4", "sk-5"] as const;

function scriptTypographyClass(code: string): string {
	switch (code) {
		case "ur":
			return "lang-ur";
		case "ar":
			return "lang-ar";
		case "bn":
			return "lang-bn";
		default:
			return "lang-ltr";
	}
}

export function HomePage() {
	const apiClient = useApiClient();

	const { data, error, isPending, isError, isFetching, refetch } = useQuery<
		Language[],
		unknown
	>({
		queryKey: ["languages"],
		queryFn: async () => {
			const result = await apiClient.GET("/api/v1/languages");
			if (result.error !== undefined) {
				throw result.error;
			}
			if (result.response && !result.response.ok) {
				throw new Error(
					`Unable to load languages (HTTP ${result.response.status}).`,
				);
			}
			return result.data?.data ?? [];
		},
	});

	const languages = data ?? [];

	return (
		<section aria-labelledby="home-heading" className="space-y-6">
			<header className="border-b border-hairline pb-5">
				<p className="text-xs font-semibold uppercase tracking-widest text-accent">
					Editorial Sanctuary
				</p>
				<h1
					id="home-heading"
					className="mt-2 font-display text-3xl font-semibold tracking-tight text-ink"
				>
					Living Languages of Qafia
				</h1>
				<p className="mt-2 text-sm leading-relaxed text-muted">
					Read and compose verse across Latin, Perso-Arabic, and Bengali scripts
					with native typography and directional fidelity.
				</p>
			</header>

			{isPending ? (
				<div
					aria-busy="true"
					aria-label="Loading active languages"
					className="grid gap-3"
				>
					{SKELETON_KEYS.map((key) => (
						<div
							key={key}
							data-testid="language-skeleton"
							className="flex items-center justify-between rounded-xl border border-hairline bg-surface p-5"
						>
							<div className="space-y-2.5">
								<div className="h-4 w-28 animate-pulse rounded bg-subtle" />
								<div className="h-6 w-36 animate-pulse rounded bg-subtle" />
							</div>
							<div className="flex items-center gap-2">
								<div className="h-6 w-10 animate-pulse rounded-full bg-subtle" />
								<div className="h-6 w-12 animate-pulse rounded-full bg-subtle" />
							</div>
						</div>
					))}
				</div>
			) : isError ? (
				<div
					role="alert"
					className="rounded-xl border border-danger/30 bg-surface p-6"
				>
					<h2 className="text-base font-semibold text-danger">
						Could not load languages
					</h2>
					<p className="mt-1.5 text-sm text-muted">
						{extractApiErrorMessage(
							error,
							"Unable to load active languages right now. Please try again.",
						)}
					</p>
					<button
						type="button"
						onClick={() => void refetch()}
						disabled={isFetching}
						className="mt-4 inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
					>
						{isFetching ? "Retrying..." : "Retry"}
					</button>
				</div>
			) : languages.length === 0 ? (
				<div className="rounded-xl border border-hairline bg-surface p-6">
					<p className="text-sm text-muted">
						No active languages configured yet.
					</p>
					<button
						type="button"
						onClick={() => void refetch()}
						disabled={isFetching}
						className="mt-4 inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-sm font-medium text-ink transition-colors hover:border-accent disabled:opacity-60"
					>
						{isFetching ? "Refreshing..." : "Refresh"}
					</button>
				</div>
			) : (
				<ul className="grid gap-3">
					{languages.map((language) => (
						<li
							key={language.code}
							className="flex flex-wrap items-center justify-between gap-4 rounded-xl border border-hairline bg-surface p-5"
						>
							<div className="min-w-0 space-y-1">
								<p className="text-sm font-medium text-muted">
									{language.name}
								</p>
								<p
									lang={language.code}
									dir={language.direction}
									className={[
										"bidi-plaintext text-2xl font-medium text-ink",
										scriptTypographyClass(language.code),
									].join(" ")}
								>
									{language.nativeName}
								</p>
							</div>

							<div className="flex shrink-0 items-center gap-2">
								<span className="rounded-full border border-hairline bg-subtle px-2.5 py-1 font-mono text-xs uppercase text-ink">
									{language.code}
								</span>
								<span className="rounded-full border border-hairline bg-subtle px-2.5 py-1 text-xs font-medium uppercase text-muted">
									{language.direction}
								</span>
							</div>
						</li>
					))}
				</ul>
			)}
		</section>
	);
}
