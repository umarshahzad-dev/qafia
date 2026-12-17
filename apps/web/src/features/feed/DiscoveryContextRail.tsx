import {
	type Trending,
	type WriterSummary,
	extractApiErrorMessage,
} from "@qafia/api-client";
import { useQuery } from "@tanstack/react-query";
import { type FormEvent, useEffect, useState } from "react";
import { Link, useLocation, useMatch, useNavigate } from "react-router";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import { useLanguagesQuery } from "../auth/AuthPrimitives";
import { WriterCard } from "./WriterCard";
import {
	buildLanguageOptions,
	languageDisplayName,
	resolveActiveDiscoveryLanguage,
} from "./discoveryUtils";

const RAIL_SKELETON_KEYS = ["rail-sk-1", "rail-sk-2", "rail-sk-3"] as const;

export function DiscoveryContextRail() {
	const apiClient = useApiClient();
	const { user } = useAuth();
	const navigate = useNavigate();
	const location = useLocation();
	const exploreMatch = useMatch("/explore/:lang");
	const { data: languages } = useLanguagesQuery();

	const searchParams = new URLSearchParams(location.search);
	const searchLangParam =
		location.pathname === "/search" ? searchParams.get("language") : null;
	const urlSearchQ =
		location.pathname === "/search" ? (searchParams.get("q") ?? "") : "";

	const [quickQuery, setQuickQuery] = useState(urlSearchQ);

	useEffect(() => {
		if (location.pathname === "/search") {
			setQuickQuery(urlSearchQ);
		}
	}, [location.pathname, urlSearchQ]);

	const activeLang = resolveActiveDiscoveryLanguage({
		routeLang: exploreMatch?.params.lang,
		searchLang: searchLangParam,
		userPrimaryLang: user?.primaryLanguage,
	});
	const activeLangName = languageDisplayName(activeLang, languages);
	const languageOptions = buildLanguageOptions(languages);

	const trendingQuery = useQuery<Trending, unknown>({
		queryKey: ["trending", activeLang, user?.id ?? "guest"],
		queryFn: async () => {
			const result = await apiClient.GET("/api/v1/trending", {
				params: { query: { language: activeLang } },
			});
			if (result.error !== undefined) {
				throw result.error;
			}
			if (result.response && !result.response.ok) {
				throw new Error(
					`Unable to load trending hashtags (HTTP ${result.response.status}).`,
				);
			}
			if (!result.data?.data || typeof result.data.data !== "object") {
				throw new Error("Trending response payload missing.");
			}
			const raw = result.data.data;
			return {
				...raw,
				hashtags: Array.isArray(raw.hashtags)
					? raw.hashtags.filter(
							(tag) =>
								tag &&
								typeof tag.normalizedTag === "string" &&
								typeof tag.displayTag === "string",
						)
					: [],
				poems: Array.isArray(raw.poems) ? raw.poems : [],
			};
		},
	});

	const writersQuery = useQuery<WriterSummary[], unknown>({
		queryKey: ["writers", "rail", activeLang, user?.id ?? "guest"],
		queryFn: async () => {
			const result = await apiClient.GET("/api/v1/discover/writers", {
				params: { query: { language: activeLang, limit: 5 } },
			});
			if (result.error !== undefined) {
				throw result.error;
			}
			if (result.response && !result.response.ok) {
				throw new Error(
					`Unable to load suggested writers (HTTP ${result.response.status}).`,
				);
			}
			const raw = result.data?.data;
			return Array.isArray(raw)
				? raw.filter(
						(writer) =>
							writer &&
							typeof writer.id === "string" &&
							typeof writer.username === "string",
					)
				: [];
		},
	});

	function handleQuickSearchSubmit(event: FormEvent<HTMLFormElement>) {
		event.preventDefault();
		const trimmed = quickQuery.trim();
		if (trimmed.length > 0) {
			navigate(`/search?q=${encodeURIComponent(trimmed)}`);
			return;
		}
		navigate("/search");
	}

	const trendingHashtags = (
		Array.isArray(trendingQuery.data?.hashtags)
			? trendingQuery.data.hashtags
			: []
	).slice(0, 8);
	const writers = Array.isArray(writersQuery.data) ? writersQuery.data : [];

	return (
		<>
			<section
				aria-labelledby="rail-quick-search-heading"
				className="rounded-xl border border-hairline bg-surface p-4"
			>
				<h2
					id="rail-quick-search-heading"
					className="text-xs font-semibold uppercase tracking-wider text-muted"
				>
					Quick search
				</h2>
				<form
					onSubmit={handleQuickSearchSubmit}
					className="mt-3 flex items-center gap-2"
				>
					<label htmlFor="quick-search-input" className="sr-only">
						Search poems and poets
					</label>
					<input
						id="quick-search-input"
						name="q"
						type="search"
						value={quickQuery}
						onChange={(event) => setQuickQuery(event.target.value)}
						placeholder="Search poems & poets..."
						className="min-h-11 min-w-0 flex-1 rounded-lg border border-hairline bg-subtle px-3 py-2 text-xs text-ink placeholder:text-muted focus:border-accent focus:outline-none"
					/>
					<button
						type="submit"
						className="inline-flex min-h-11 shrink-0 items-center justify-center rounded-lg bg-accent px-3 py-2 text-xs font-medium text-surface transition-opacity hover:opacity-90"
					>
						Search
					</button>
				</form>
			</section>

			<section
				aria-labelledby="rail-languages-heading"
				className="rounded-xl border border-hairline bg-surface p-4"
			>
				<div className="flex items-center justify-between gap-2">
					<h2
						id="rail-languages-heading"
						className="text-xs font-semibold uppercase tracking-wider text-muted"
					>
						Languages
					</h2>
					<Link
						to="/explore"
						className="text-xs font-medium text-accent hover:underline"
					>
						All
					</Link>
				</div>
				<ul className="mt-3 flex flex-wrap gap-1.5">
					{languageOptions.map((lang) => {
						const active = lang.code === activeLang;
						return (
							<li key={lang.code} lang={lang.code} dir={lang.direction}>
								<Link
									to={`/explore/${lang.code}`}
									aria-current={active ? "page" : undefined}
									className={[
										"bidi-plaintext inline-flex min-h-9 items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs transition-colors",
										active
											? "border-accent bg-subtle font-semibold text-accent"
											: "border-hairline bg-subtle text-ink hover:border-accent",
									].join(" ")}
								>
									<span className="font-medium">{lang.nativeName}</span>
									<span className="font-mono text-[10px] uppercase text-muted">
										{lang.code}
									</span>
								</Link>
							</li>
						);
					})}
				</ul>
			</section>

			<section
				aria-labelledby="rail-trending-heading"
				className="rounded-xl border border-hairline bg-surface p-4"
			>
				<div className="flex items-center justify-between gap-2">
					<h2
						id="rail-trending-heading"
						className="text-xs font-semibold uppercase tracking-wider text-muted"
					>
						24h Trending · {activeLangName}
					</h2>
					<Link
						to={`/explore/${activeLang}`}
						className="text-xs font-medium text-accent hover:underline"
					>
						Explore
					</Link>
				</div>

				{trendingQuery.isPending ? (
					<div
						aria-busy="true"
						aria-label="Loading 24h trending"
						className="mt-3 space-y-2"
					>
						{RAIL_SKELETON_KEYS.map((key) => (
							<div
								key={key}
								className="h-9 animate-pulse rounded-lg bg-subtle"
							/>
						))}
					</div>
				) : trendingQuery.isError ? (
					<div
						role="alert"
						className="mt-3 rounded-lg border border-danger/30 bg-canvas p-3"
					>
						<p className="text-xs font-medium text-danger">
							{extractApiErrorMessage(
								trendingQuery.error,
								"Unable to load trending hashtags.",
							)}
						</p>
						<button
							type="button"
							onClick={() => void trendingQuery.refetch()}
							disabled={trendingQuery.isFetching}
							className="mt-2 inline-flex min-h-9 items-center rounded-lg border border-hairline bg-surface px-3 py-1 text-xs font-medium text-ink transition-colors hover:border-accent disabled:opacity-60"
						>
							{trendingQuery.isFetching ? "Retrying..." : "Retry"}
						</button>
					</div>
				) : trendingHashtags.length === 0 ? (
					<div className="mt-3 space-y-2">
						<p className="text-xs leading-relaxed text-muted">
							No trending hashtags in {activeLangName} yet.
						</p>
						<Link
							to={`/explore/${activeLang}`}
							className="inline-flex text-xs font-medium text-accent hover:underline"
						>
							Browse {activeLangName}
						</Link>
					</div>
				) : (
					<ul className="mt-3 space-y-1.5">
						{trendingHashtags.map((tag) => (
							<li key={tag.normalizedTag}>
								<Link
									to={`/explore/${activeLang}?hashtag=${encodeURIComponent(tag.normalizedTag)}`}
									className="flex min-h-10 items-center justify-between gap-2 rounded-lg border border-hairline bg-canvas px-3 py-1.5 text-xs transition-colors hover:border-accent"
								>
									<span className="bidi-plaintext truncate font-medium text-ink">
										#{tag.displayTag}
									</span>
									<span className="shrink-0 tabular-nums text-[11px] text-muted">
										{tag.poemCount} {tag.poemCount === 1 ? "poem" : "poems"}
									</span>
								</Link>
							</li>
						))}
					</ul>
				)}
			</section>

			<section
				aria-labelledby="rail-writers-heading"
				className="rounded-xl border border-hairline bg-surface p-4"
			>
				<div className="flex items-center justify-between gap-2">
					<h2
						id="rail-writers-heading"
						className="text-xs font-semibold uppercase tracking-wider text-muted"
					>
						Suggested Writers
					</h2>
					<Link
						to={`/explore/${activeLang}`}
						className="text-xs font-medium text-accent hover:underline"
					>
						See all
					</Link>
				</div>

				{writersQuery.isPending ? (
					<div
						aria-busy="true"
						aria-label="Loading suggested writers"
						className="mt-3 space-y-2.5"
					>
						{RAIL_SKELETON_KEYS.map((key) => (
							<div
								key={key}
								className="h-16 animate-pulse rounded-lg bg-subtle"
							/>
						))}
					</div>
				) : writersQuery.isError ? (
					<div
						role="alert"
						className="mt-3 rounded-lg border border-danger/30 bg-canvas p-3"
					>
						<p className="text-xs font-medium text-danger">
							{extractApiErrorMessage(
								writersQuery.error,
								"Unable to load suggested writers.",
							)}
						</p>
						<button
							type="button"
							onClick={() => void writersQuery.refetch()}
							disabled={writersQuery.isFetching}
							className="mt-2 inline-flex min-h-9 items-center rounded-lg border border-hairline bg-surface px-3 py-1 text-xs font-medium text-ink transition-colors hover:border-accent disabled:opacity-60"
						>
							{writersQuery.isFetching ? "Retrying..." : "Retry"}
						</button>
					</div>
				) : writers.length === 0 ? (
					<div className="mt-3 space-y-2">
						<p className="text-xs leading-relaxed text-muted">
							No suggested writers in {activeLangName} yet.
						</p>
						<Link
							to={`/explore/${activeLang}`}
							className="inline-flex text-xs font-medium text-accent hover:underline"
						>
							Explore {activeLangName}
						</Link>
					</div>
				) : (
					<ul className="mt-3 space-y-2.5">
						{writers.map((writer) => (
							<li key={writer.id}>
								<WriterCard writer={writer} variant="compact" />
							</li>
						))}
					</ul>
				)}
			</section>
		</>
	);
}
