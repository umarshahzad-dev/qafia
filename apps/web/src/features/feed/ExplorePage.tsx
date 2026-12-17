import {
	type Pagination,
	type Poem,
	type Trending,
	type WriterSummary,
	extractApiErrorMessage,
} from "@qafia/api-client";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { Link, useParams, useSearchParams } from "react-router";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import { useLanguagesQuery } from "../auth/AuthPrimitives";
import { PoemCard } from "./PoemCard";
import { WriterCard } from "./WriterCard";
import {
	buildLanguageOptions,
	isSupportedLanguageCode,
	languageDisplayName,
	normalizeSupportedLanguageCode,
} from "./discoveryUtils";

type ExploreSort = "popular" | "recent";

interface ExplorePageData {
	data: Poem[];
	pagination: Pagination;
}

const EXPLORE_SKELETON_KEYS = ["ex-sk-1", "ex-sk-2", "ex-sk-3"] as const;

export function ExplorePage() {
	const apiClient = useApiClient();
	const { user } = useAuth();
	const { lang: routeLangParam } = useParams<{ lang?: string }>();
	const [searchParams, setSearchParams] = useSearchParams();
	const { data: languages } = useLanguagesQuery();

	const languageOptions = buildLanguageOptions(languages);
	const normalizedLang = normalizeSupportedLanguageCode(routeLangParam);
	const hasInvalidLang =
		routeLangParam !== undefined &&
		routeLangParam.trim().length > 0 &&
		normalizedLang === null;

	const rawSort = (searchParams.get("sort") ?? "popular").trim().toLowerCase();
	const sort: ExploreSort = rawSort === "recent" ? "recent" : "popular";

	const rawHashtag = (searchParams.get("hashtag") ?? "")
		.trim()
		.replace(/^#+/, "");

	const activeLang = normalizedLang ?? "";
	const activeLangName = activeLang
		? languageDisplayName(activeLang, languages)
		: "All languages";

	const trendingLanguage =
		activeLang ||
		(isSupportedLanguageCode(user?.primaryLanguage)
			? user.primaryLanguage
			: "en");
	const trendingLanguageName = languageDisplayName(trendingLanguage, languages);

	const trendingQuery = useQuery<Trending, unknown>({
		queryKey: ["trending", trendingLanguage, user?.id ?? "guest"],
		enabled: !hasInvalidLang,
		queryFn: async () => {
			const result = await apiClient.GET("/api/v1/trending", {
				params: { query: { language: trendingLanguage } },
			});
			if (result.error !== undefined) {
				throw result.error;
			}
			if (result.response && !result.response.ok) {
				throw new Error(
					`Unable to load trending hashtags (HTTP ${result.response.status}).`,
				);
			}
			if (!result.data?.data) {
				throw new Error("Trending response payload missing.");
			}
			return result.data.data;
		},
	});

	const writersQuery = useQuery<WriterSummary[], unknown>({
		queryKey: ["writers", "explore", activeLang || "all", user?.id ?? "guest"],
		enabled: !hasInvalidLang,
		queryFn: async () => {
			const result = await apiClient.GET("/api/v1/discover/writers", {
				params: {
					query: {
						...(activeLang ? { language: activeLang } : {}),
						limit: 6,
					},
				},
			});
			if (result.error !== undefined) {
				throw result.error;
			}
			if (result.response && !result.response.ok) {
				throw new Error(
					`Unable to load suggested writers (HTTP ${result.response.status}).`,
				);
			}
			return result.data?.data ?? [];
		},
	});

	const poemsQuery = useInfiniteQuery<ExplorePageData, unknown>({
		queryKey: [
			"explore",
			activeLang || "all",
			sort,
			rawHashtag,
			user?.id ?? "guest",
		],
		enabled: !hasInvalidLang,
		initialPageParam: undefined as string | undefined,
		queryFn: async ({ pageParam }) => {
			const cursor = typeof pageParam === "string" ? pageParam : undefined;
			const result = await apiClient.GET("/api/v1/explore", {
				params: {
					query: {
						...(activeLang ? { language: activeLang } : {}),
						...(rawHashtag ? { hashtag: rawHashtag } : {}),
						sort,
						limit: 20,
						...(cursor ? { cursor } : {}),
					},
				},
			});
			if (result.error !== undefined) {
				throw result.error;
			}
			if (result.response && !result.response.ok) {
				throw new Error(
					`Unable to load explore poems (HTTP ${result.response.status}).`,
				);
			}
			return {
				data: result.data?.data ?? [],
				pagination: result.data?.pagination ?? { hasMore: false },
			};
		},
		getNextPageParam: (lastPage) =>
			lastPage.pagination.hasMore ? lastPage.pagination.nextCursor : undefined,
	});

	function updateSort(nextSort: ExploreSort) {
		const next = new URLSearchParams(searchParams);
		if (nextSort === "popular") {
			next.delete("sort");
		} else {
			next.set("sort", nextSort);
		}
		setSearchParams(next);
	}

	function selectHashtag(tag: string) {
		const clean = tag.trim().replace(/^#+/, "");
		const next = new URLSearchParams(searchParams);
		if (clean) {
			next.set("hashtag", clean);
		} else {
			next.delete("hashtag");
		}
		setSearchParams(next);
	}

	function clearHashtag() {
		const next = new URLSearchParams(searchParams);
		next.delete("hashtag");
		setSearchParams(next);
	}

	if (hasInvalidLang) {
		return (
			<section aria-labelledby="invalid-lang-heading" className="space-y-5">
				<div
					role="alert"
					className="rounded-xl border border-danger/30 bg-surface p-6"
				>
					<h1
						id="invalid-lang-heading"
						className="font-display text-2xl font-semibold text-ink"
					>
						Unsupported language community
					</h1>
					<p className="mt-2 text-sm text-muted">
						“{routeLangParam}” is not one of Qafia’s supported poetry languages.
						Choose a language community below to explore.
					</p>
					<div className="mt-4 flex flex-wrap gap-2">
						<Link
							to="/explore"
							className="inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90"
						>
							All languages
						</Link>
						{languageOptions.map((opt) => (
							<Link
								key={opt.code}
								to={`/explore/${opt.code}`}
								lang={opt.code}
								dir={opt.direction}
								className="bidi-plaintext inline-flex min-h-11 items-center gap-1.5 rounded-lg border border-hairline bg-subtle px-3.5 py-2 text-xs font-medium text-ink transition-colors hover:border-accent"
							>
								<span>{opt.nativeName}</span>
								<span className="font-mono uppercase text-muted">
									{opt.code}
								</span>
							</Link>
						))}
					</div>
				</div>
			</section>
		);
	}

	const sortQuery = sort === "recent" ? "?sort=recent" : "";
	const trendingTags = trendingQuery.data?.hashtags ?? [];
	const writers = writersQuery.data ?? [];
	const poems = poemsQuery.data?.pages.flatMap((page) => page.data) ?? [];

	return (
		<section aria-labelledby="explore-heading" className="space-y-6">
			<header className="border-b border-hairline pb-5">
				<p className="text-xs font-semibold uppercase tracking-widest text-accent">
					Community Discovery
				</p>
				<h1
					id="explore-heading"
					className="mt-2 font-display text-3xl font-semibold tracking-tight text-ink"
				>
					{activeLang ? `Explore ${activeLangName}` : "Explore Qafia"}
				</h1>
				<p className="mt-2 text-sm leading-relaxed text-muted">
					Browse poetry communities, 24h trending hashtags, and emerging voices.
				</p>
			</header>

			<nav
				aria-label="Language community tabs"
				className="flex flex-wrap items-center gap-2"
			>
				<Link
					to={`/explore${sortQuery}`}
					aria-current={activeLang === "" ? "page" : undefined}
					className={[
						"inline-flex min-h-11 items-center rounded-full border px-4 py-1.5 text-xs font-medium transition-colors",
						activeLang === ""
							? "border-accent bg-subtle text-accent"
							: "border-hairline bg-surface text-muted hover:text-ink",
					].join(" ")}
				>
					All
				</Link>
				{languageOptions.map((opt) => {
					const active = activeLang === opt.code;
					return (
						<Link
							key={opt.code}
							to={`/explore/${opt.code}${sortQuery}`}
							lang={opt.code}
							dir={opt.direction}
							aria-current={active ? "page" : undefined}
							className={[
								"bidi-plaintext inline-flex min-h-11 items-center gap-1.5 rounded-full border px-4 py-1.5 text-xs font-medium transition-colors",
								active
									? "border-accent bg-subtle text-accent"
									: "border-hairline bg-surface text-muted hover:text-ink",
							].join(" ")}
						>
							<span>{opt.nativeName}</span>
							<span className="font-mono text-[10px] uppercase text-muted">
								{opt.code}
							</span>
						</Link>
					);
				})}
			</nav>

			<div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-hairline bg-surface p-3.5">
				<div className="flex flex-wrap items-center gap-2">
					<span className="text-xs font-semibold uppercase tracking-wider text-muted">
						Sort
					</span>
					<button
						type="button"
						aria-pressed={sort === "popular"}
						onClick={() => updateSort("popular")}
						className={[
							"inline-flex min-h-11 items-center rounded-lg border px-3.5 py-1.5 text-xs font-medium transition-colors",
							sort === "popular"
								? "border-accent bg-subtle text-accent"
								: "border-hairline bg-canvas text-muted hover:text-ink",
						].join(" ")}
					>
						Popular
					</button>
					<button
						type="button"
						aria-pressed={sort === "recent"}
						onClick={() => updateSort("recent")}
						className={[
							"inline-flex min-h-11 items-center rounded-lg border px-3.5 py-1.5 text-xs font-medium transition-colors",
							sort === "recent"
								? "border-accent bg-subtle text-accent"
								: "border-hairline bg-canvas text-muted hover:text-ink",
						].join(" ")}
					>
						Recent
					</button>
				</div>

				{rawHashtag && (
					<div className="flex items-center gap-2">
						<span className="bidi-plaintext rounded-full border border-accent bg-subtle px-3 py-1 text-xs font-medium text-accent">
							#{rawHashtag}
						</span>
						<button
							type="button"
							aria-label="Clear hashtag filter"
							onClick={clearHashtag}
							className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-canvas px-3 py-1.5 text-xs font-medium text-ink transition-colors hover:border-accent"
						>
							Clear
						</button>
					</div>
				)}
			</div>

			<section
				aria-labelledby="explore-trending-heading"
				className="rounded-xl border border-hairline bg-surface p-4"
			>
				<div className="flex items-center justify-between gap-2">
					<h2
						id="explore-trending-heading"
						className="text-xs font-semibold uppercase tracking-wider text-muted"
					>
						24h Trending Hashtags · {trendingLanguageName}
					</h2>
				</div>

				{trendingQuery.isPending ? (
					<div
						aria-busy="true"
						aria-label="Loading trending hashtags"
						className="mt-3 flex flex-wrap gap-2"
					>
						{EXPLORE_SKELETON_KEYS.map((key) => (
							<div
								key={key}
								className="h-9 w-24 animate-pulse rounded-full bg-subtle"
							/>
						))}
					</div>
				) : trendingQuery.isError ? (
					<div
						role="alert"
						className="mt-3 flex flex-wrap items-center justify-between gap-2 rounded-lg border border-danger/30 bg-canvas p-3"
					>
						<p className="text-xs text-danger">
							{extractApiErrorMessage(
								trendingQuery.error,
								"Unable to load trending hashtags.",
							)}
						</p>
						<button
							type="button"
							onClick={() => void trendingQuery.refetch()}
							disabled={trendingQuery.isFetching}
							className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-3 py-1.5 text-xs font-medium text-ink hover:border-accent"
						>
							{trendingQuery.isFetching ? "Retrying..." : "Retry"}
						</button>
					</div>
				) : trendingTags.length === 0 ? (
					<p className="mt-3 text-xs text-muted">
						No trending hashtags in {trendingLanguageName} over the past 24
						hours.
					</p>
				) : (
					<ul className="mt-3 flex flex-wrap gap-2">
						{trendingTags.map((tag) => {
							const selected =
								rawHashtag.toLowerCase() === tag.normalizedTag.toLowerCase();
							return (
								<li key={tag.normalizedTag}>
									<button
										type="button"
										aria-pressed={selected}
										onClick={() => selectHashtag(tag.normalizedTag)}
										className={[
											"bidi-plaintext inline-flex min-h-11 items-center gap-1.5 rounded-full border px-3.5 py-1.5 text-xs transition-colors",
											selected
												? "border-accent bg-subtle font-semibold text-accent"
												: "border-hairline bg-canvas text-ink hover:border-accent",
										].join(" ")}
									>
										<span>#{tag.displayTag}</span>
										<span className="tabular-nums text-[11px] text-muted">
											{tag.poemCount}
										</span>
									</button>
								</li>
							);
						})}
					</ul>
				)}
			</section>

			<section aria-labelledby="explore-writers-heading" className="space-y-3">
				<h2
					id="explore-writers-heading"
					className="text-xs font-semibold uppercase tracking-wider text-muted"
				>
					{activeLang
						? `Suggested Poets in ${activeLangName}`
						: "Suggested Poets"}
				</h2>

				{writersQuery.isPending ? (
					<div
						aria-busy="true"
						aria-label="Loading suggested poets"
						className="grid gap-3 sm:grid-cols-2"
					>
						<div className="h-24 animate-pulse rounded-xl border border-hairline bg-surface" />
						<div className="h-24 animate-pulse rounded-xl border border-hairline bg-surface" />
					</div>
				) : writersQuery.isError ? (
					<div
						role="alert"
						className="rounded-xl border border-danger/30 bg-surface p-4"
					>
						<p className="text-xs font-medium text-danger">
							{extractApiErrorMessage(
								writersQuery.error,
								"Unable to load suggested poets.",
							)}
						</p>
						<button
							type="button"
							onClick={() => void writersQuery.refetch()}
							disabled={writersQuery.isFetching}
							className="mt-2 inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-3 py-1.5 text-xs font-medium text-ink hover:border-accent"
						>
							{writersQuery.isFetching ? "Retrying..." : "Retry"}
						</button>
					</div>
				) : writers.length === 0 ? (
					<div className="rounded-xl border border-hairline bg-surface p-4 text-xs text-muted">
						No suggested poets to show right now.
					</div>
				) : (
					<ul className="grid gap-3 sm:grid-cols-2">
						{writers.map((writer) => (
							<li key={writer.id}>
								<WriterCard writer={writer} variant="full" />
							</li>
						))}
					</ul>
				)}
			</section>

			<section aria-labelledby="explore-poems-heading" className="space-y-4">
				<h2
					id="explore-poems-heading"
					className="text-xs font-semibold uppercase tracking-wider text-muted"
				>
					{rawHashtag
						? `Poems tagged #${rawHashtag}`
						: activeLang
							? `${activeLangName} Poems`
							: "Poems"}
				</h2>

				{poemsQuery.isPending ? (
					<div
						aria-busy="true"
						aria-label="Loading explore poems"
						className="space-y-4"
					>
						{EXPLORE_SKELETON_KEYS.map((key) => (
							<div
								key={key}
								className="h-44 animate-pulse rounded-xl border border-hairline bg-surface"
							/>
						))}
					</div>
				) : poemsQuery.isError ? (
					<div
						role="alert"
						className="rounded-xl border border-danger/30 bg-surface p-6"
					>
						<h3 className="text-base font-semibold text-danger">
							Could not load explore poems
						</h3>
						<p className="mt-1.5 text-sm text-muted">
							{extractApiErrorMessage(
								poemsQuery.error,
								"Unable to load poems right now. Please try again.",
							)}
						</p>
						<button
							type="button"
							onClick={() => void poemsQuery.refetch()}
							disabled={poemsQuery.isFetching}
							className="mt-4 inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
						>
							{poemsQuery.isFetching ? "Retrying..." : "Retry"}
						</button>
					</div>
				) : poems.length === 0 ? (
					<div className="rounded-xl border border-hairline bg-surface p-6">
						<p className="text-sm font-medium text-ink">
							{rawHashtag
								? `No poems tagged #${rawHashtag}${activeLang ? ` in ${activeLangName}` : ""} yet.`
								: activeLang
									? `No poems in ${activeLangName} yet — write the first one`
									: "No published poems to explore yet."}
						</p>
						<p className="mt-1 text-xs text-muted">
							{rawHashtag
								? "Try clearing the hashtag filter or publishing a verse with this tag."
								: "Share your verse with the community."}
						</p>
						<div className="mt-4 flex flex-wrap gap-2">
							{rawHashtag && (
								<button
									type="button"
									onClick={clearHashtag}
									className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-sm font-medium text-ink transition-colors hover:border-accent"
								>
									Clear hashtag filter
								</button>
							)}
							<Link
								to="/write"
								className="inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90"
							>
								Write a poem
							</Link>
						</div>
					</div>
				) : (
					<div className="space-y-4">
						<ul className="space-y-4">
							{poems.map((poem) => (
								<li key={poem.id}>
									<PoemCard poem={poem} />
								</li>
							))}
						</ul>

						{poemsQuery.hasNextPage && (
							<div className="pt-2">
								<button
									type="button"
									onClick={() => void poemsQuery.fetchNextPage()}
									disabled={poemsQuery.isFetchingNextPage}
									className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-sm font-medium text-ink transition-colors hover:border-accent disabled:opacity-60"
								>
									{poemsQuery.isFetchingNextPage
										? "Loading more..."
										: "Load more"}
								</button>
							</div>
						)}
					</div>
				)}
			</section>
		</section>
	);
}
