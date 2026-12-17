import {
	type FollowingFeedItem,
	type Pagination,
	type Poem,
	extractApiErrorMessage,
} from "@qafia/api-client";
import { useInfiniteQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Link } from "react-router";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import { useLanguagesQuery } from "../auth/AuthPrimitives";
import { PoemCard } from "../feed/PoemCard";
import {
	buildLanguageOptions,
	languageDisplayName,
} from "../feed/discoveryUtils";

type HomeTab = "for-you" | "following";

interface ForYouPageData {
	data: Poem[];
	pagination: Pagination;
}

interface FollowingPageData {
	data: FollowingFeedItem[];
	pagination: Pagination;
}

const FEED_SKELETON_KEYS = ["feed-sk-1", "feed-sk-2", "feed-sk-3"] as const;

function FeedSkeleton({ label }: { label: string }) {
	return (
		<div aria-busy="true" aria-label={label} className="space-y-4">
			{FEED_SKELETON_KEYS.map((key) => (
				<div
					key={key}
					data-testid="feed-poem-skeleton"
					className="rounded-xl border border-hairline bg-surface p-5"
				>
					<div className="flex items-center gap-3">
						<div className="h-9 w-9 animate-pulse rounded-full bg-subtle" />
						<div className="space-y-2">
							<div className="h-3.5 w-32 animate-pulse rounded bg-subtle" />
							<div className="h-3 w-20 animate-pulse rounded bg-subtle" />
						</div>
					</div>
					<div className="mt-4 h-5 w-48 animate-pulse rounded bg-subtle" />
					<div className="mt-3 space-y-2">
						<div className="h-4 w-full animate-pulse rounded bg-subtle" />
						<div className="h-4 w-5/6 animate-pulse rounded bg-subtle" />
						<div className="h-4 w-2/3 animate-pulse rounded bg-subtle" />
					</div>
				</div>
			))}
		</div>
	);
}

export function HomePage() {
	const apiClient = useApiClient();
	const { status, user } = useAuth();
	const { data: languages } = useLanguagesQuery();

	const [selectedTab, setSelectedTab] = useState<HomeTab>("for-you");
	const [languageFilter, setLanguageFilter] = useState<string>("");

	const isAuthenticated = status === "authenticated" && user !== null;
	const activeTab: HomeTab =
		isAuthenticated && selectedTab === "following" ? "following" : "for-you";

	const languageOptions = buildLanguageOptions(languages);

	const forYouQuery = useInfiniteQuery<ForYouPageData, unknown>({
		queryKey: ["feed-for-you", languageFilter, user?.id ?? "guest"],
		enabled: activeTab === "for-you",
		initialPageParam: undefined as string | undefined,
		queryFn: async ({ pageParam }) => {
			const cursor = typeof pageParam === "string" ? pageParam : undefined;
			const result = await apiClient.GET("/api/v1/feeds/for-you", {
				params: {
					query: {
						limit: 20,
						...(languageFilter ? { language: languageFilter } : {}),
						...(cursor ? { cursor } : {}),
					},
				},
			});
			if (result.error !== undefined) {
				throw result.error;
			}
			if (result.response && !result.response.ok) {
				throw new Error(
					`Unable to load For You feed (HTTP ${result.response.status}).`,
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

	const followingQuery = useInfiniteQuery<FollowingPageData, unknown>({
		queryKey: ["feed-following", user?.id ?? "guest"],
		enabled: isAuthenticated && activeTab === "following",
		initialPageParam: undefined as string | undefined,
		queryFn: async ({ pageParam }) => {
			const cursor = typeof pageParam === "string" ? pageParam : undefined;
			const result = await apiClient.GET("/api/v1/feeds/following", {
				params: {
					query: {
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
					`Unable to load Following feed (HTTP ${result.response.status}).`,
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

	const forYouPoems =
		forYouQuery.data?.pages.flatMap((page) => page.data) ?? [];
	const followingItems =
		followingQuery.data?.pages.flatMap((page) => page.data) ?? [];
	const activeLangName = languageFilter
		? languageDisplayName(languageFilter, languages)
		: "";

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
					Poetry Feed
				</h1>
				<p className="mt-2 text-sm leading-relaxed text-muted">
					Discover verse across English, Urdu, Turkish, Bengali, and Arabic with
					native script typography.
				</p>
			</header>

			{status === "unauthenticated" && (
				<aside
					aria-label="Join Qafia"
					className="flex flex-wrap items-center justify-between gap-4 rounded-xl border border-hairline bg-surface p-4"
				>
					<div className="min-w-0 flex-1">
						<p className="font-display text-base font-semibold text-ink">
							A quiet sanctuary for multilingual poetry.
						</p>
						<p className="mt-1 text-xs leading-relaxed text-muted">
							Sign in to follow poets, curate chapbooks, and publish your own
							verse.
						</p>
					</div>
					<div className="flex shrink-0 items-center gap-2">
						<Link
							to="/login"
							className="inline-flex min-h-11 items-center justify-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-xs font-medium text-ink transition-colors hover:border-accent"
						>
							Sign in
						</Link>
						<Link
							to="/register"
							className="inline-flex min-h-11 items-center justify-center rounded-lg bg-accent px-4 py-2 text-xs font-medium text-surface transition-opacity hover:opacity-90"
						>
							Join
						</Link>
					</div>
				</aside>
			)}

			<div
				role="tablist"
				aria-label="Home feed views"
				className="flex items-center gap-2 border-b border-hairline pb-3"
			>
				<button
					type="button"
					role="tab"
					id="tab-for-you"
					aria-selected={activeTab === "for-you"}
					aria-controls="panel-for-you"
					onClick={() => setSelectedTab("for-you")}
					className={[
						"inline-flex min-h-11 items-center rounded-lg border px-4 py-2 text-sm font-medium transition-colors",
						activeTab === "for-you"
							? "border-accent bg-subtle text-accent"
							: "border-hairline bg-surface text-muted hover:text-ink",
					].join(" ")}
				>
					For You
				</button>
				{isAuthenticated && (
					<button
						type="button"
						role="tab"
						id="tab-following"
						aria-selected={activeTab === "following"}
						aria-controls="panel-following"
						onClick={() => setSelectedTab("following")}
						className={[
							"inline-flex min-h-11 items-center rounded-lg border px-4 py-2 text-sm font-medium transition-colors",
							activeTab === "following"
								? "border-accent bg-subtle text-accent"
								: "border-hairline bg-surface text-muted hover:text-ink",
						].join(" ")}
					>
						Following
					</button>
				)}
			</div>

			{activeTab === "for-you" ? (
				<div
					id="panel-for-you"
					role="tabpanel"
					aria-labelledby="tab-for-you"
					className="space-y-5"
				>
					<fieldset
						aria-label="Filter feed by language"
						className="flex flex-wrap items-center gap-2 border-0 p-0"
					>
						<button
							type="button"
							aria-pressed={languageFilter === ""}
							onClick={() => setLanguageFilter("")}
							className={[
								"min-h-11 rounded-full border px-3.5 py-1.5 text-xs font-medium transition-colors",
								languageFilter === ""
									? "border-accent bg-subtle text-accent"
									: "border-hairline bg-surface text-muted hover:text-ink",
							].join(" ")}
						>
							All
						</button>
						{languageOptions.map((opt) => {
							const active = languageFilter === opt.code;
							return (
								<button
									key={opt.code}
									type="button"
									lang={opt.code}
									dir={opt.direction}
									aria-pressed={active}
									onClick={() => setLanguageFilter(opt.code)}
									className={[
										"bidi-plaintext inline-flex min-h-11 items-center gap-1.5 rounded-full border px-3.5 py-1.5 text-xs font-medium transition-colors",
										active
											? "border-accent bg-subtle text-accent"
											: "border-hairline bg-surface text-muted hover:text-ink",
									].join(" ")}
								>
									<span>{opt.nativeName}</span>
								</button>
							);
						})}
					</fieldset>

					{forYouQuery.isPending ? (
						<FeedSkeleton label="Loading For You feed" />
					) : forYouQuery.isError ? (
						<div
							role="alert"
							className="rounded-xl border border-danger/30 bg-surface p-6"
						>
							<h2 className="text-base font-semibold text-danger">
								Could not load For You feed
							</h2>
							<p className="mt-1.5 text-sm text-muted">
								{extractApiErrorMessage(
									forYouQuery.error,
									"Unable to load poems right now. Please try again.",
								)}
							</p>
							<button
								type="button"
								onClick={() => void forYouQuery.refetch()}
								disabled={forYouQuery.isFetching}
								className="mt-4 inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
							>
								{forYouQuery.isFetching ? "Retrying..." : "Retry"}
							</button>
						</div>
					) : forYouPoems.length === 0 ? (
						<div className="rounded-xl border border-hairline bg-surface p-6">
							<p className="text-sm font-medium text-ink">
								{languageFilter
									? `No poems in ${activeLangName} yet — write the first one.`
									: "No poems in your feed yet."}
							</p>
							<p className="mt-1 text-xs text-muted">
								{languageFilter
									? "Switch back to All languages or compose a verse in this language."
									: "Explore language communities or share your first poem."}
							</p>
							<div className="mt-4 flex flex-wrap gap-2">
								{languageFilter ? (
									<button
										type="button"
										onClick={() => setLanguageFilter("")}
										className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-sm font-medium text-ink transition-colors hover:border-accent"
									>
										Show all languages
									</button>
								) : (
									<Link
										to="/explore"
										className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-sm font-medium text-ink transition-colors hover:border-accent"
									>
										Explore communities
									</Link>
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
								{forYouPoems.map((poem) => (
									<li key={poem.id}>
										<PoemCard poem={poem} />
									</li>
								))}
							</ul>

							{forYouQuery.hasNextPage && (
								<div className="pt-2">
									<button
										type="button"
										onClick={() => void forYouQuery.fetchNextPage()}
										disabled={forYouQuery.isFetchingNextPage}
										className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-sm font-medium text-ink transition-colors hover:border-accent disabled:opacity-60"
									>
										{forYouQuery.isFetchingNextPage
											? "Loading more..."
											: "Load more"}
									</button>
								</div>
							)}
						</div>
					)}
				</div>
			) : (
				<div
					id="panel-following"
					role="tabpanel"
					aria-labelledby="tab-following"
					className="space-y-5"
				>
					{followingQuery.isPending ? (
						<FeedSkeleton label="Loading Following feed" />
					) : followingQuery.isError ? (
						<div
							role="alert"
							className="rounded-xl border border-danger/30 bg-surface p-6"
						>
							<h2 className="text-base font-semibold text-danger">
								Could not load Following feed
							</h2>
							<p className="mt-1.5 text-sm text-muted">
								{extractApiErrorMessage(
									followingQuery.error,
									"Unable to load your Following feed right now. Please try again.",
								)}
							</p>
							<button
								type="button"
								onClick={() => void followingQuery.refetch()}
								disabled={followingQuery.isFetching}
								className="mt-4 inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
							>
								{followingQuery.isFetching ? "Retrying..." : "Retry"}
							</button>
						</div>
					) : followingItems.length === 0 ? (
						<div className="rounded-xl border border-hairline bg-surface p-6">
							<p className="text-sm font-medium text-ink">
								Your Following feed is quiet.
							</p>
							<p className="mt-1 text-xs text-muted">
								Follow poets across Qafia to see their latest published poems
								and reposts here.
							</p>
							<Link
								to="/explore"
								className="mt-4 inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90"
							>
								Discover poets
							</Link>
						</div>
					) : (
						<div className="space-y-4">
							<ul className="space-y-4">
								{followingItems.map((item) => (
									<li
										key={`${item.type}:${item.poem.id}:${item.activityAt}:${item.repostedBy?.id ?? "direct"}`}
									>
										<PoemCard
											poem={item.poem}
											repostedBy={
												item.type === "repost" ? item.repostedBy : undefined
											}
										/>
									</li>
								))}
							</ul>

							{followingQuery.hasNextPage && (
								<div className="pt-2">
									<button
										type="button"
										onClick={() => void followingQuery.fetchNextPage()}
										disabled={followingQuery.isFetchingNextPage}
										className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-sm font-medium text-ink transition-colors hover:border-accent disabled:opacity-60"
									>
										{followingQuery.isFetchingNextPage
											? "Loading more..."
											: "Load more"}
									</button>
								</div>
							)}
						</div>
					)}
				</div>
			)}
		</section>
	);
}
