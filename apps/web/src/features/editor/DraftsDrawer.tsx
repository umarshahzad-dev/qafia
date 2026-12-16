import {
	type Pagination,
	type Poem,
	extractApiErrorMessage,
} from "@qafia/api-client";
import { useInfiniteQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Link } from "react-router";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import {
	formatPoemDate,
	poemDirection,
	poemTitleFontClass,
} from "../../shared/poetry";

type PoemStatusFilter = "draft" | "published" | "archived";

interface MyPoemsPageData {
	data: Poem[];
	pagination: Pagination;
}

const STATUS_TABS: readonly { value: PoemStatusFilter; label: string }[] = [
	{ value: "draft", label: "Drafts" },
	{ value: "published", label: "Published" },
	{ value: "archived", label: "Archived" },
];

export interface DraftsDrawerProps {
	activePoemId?: string;
}

export function DraftsDrawer({ activePoemId }: DraftsDrawerProps) {
	const apiClient = useApiClient();
	const { user } = useAuth();
	const [open, setOpen] = useState(false);
	const [statusFilter, setStatusFilter] = useState<PoemStatusFilter>("draft");

	const {
		data,
		error,
		isPending,
		isError,
		isFetching,
		hasNextPage,
		isFetchingNextPage,
		fetchNextPage,
		refetch,
	} = useInfiniteQuery<MyPoemsPageData, unknown>({
		queryKey: ["my-poems", user?.id ?? "guest", statusFilter],
		enabled: open && Boolean(user?.id),
		initialPageParam: undefined as string | undefined,
		queryFn: async ({ pageParam }) => {
			const cursor = typeof pageParam === "string" ? pageParam : undefined;
			const result = await apiClient.GET("/api/v1/poems/mine", {
				params: {
					query: {
						status: statusFilter,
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
					`Unable to load poems (HTTP ${result.response.status}).`,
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

	const poems = data?.pages.flatMap((page) => page.data) ?? [];

	return (
		<section
			aria-label="My Drafts & Poems"
			className="rounded-xl border border-hairline bg-surface"
		>
			<div className="flex items-center justify-between gap-3 px-4 py-3">
				<div>
					<h2 className="text-sm font-semibold text-ink">
						My Drafts &amp; Poems
					</h2>
					<p className="text-xs text-muted">
						Switch between saved drafts, published verses, and archived pieces.
					</p>
				</div>
				<button
					type="button"
					aria-expanded={open}
					onClick={() => setOpen((prev) => !prev)}
					className="inline-flex min-h-11 shrink-0 items-center rounded-lg border border-hairline bg-subtle px-3.5 py-2 text-xs font-medium text-ink transition-colors hover:border-accent"
				>
					{open ? "Hide" : "Browse"}
				</button>
			</div>

			{open && (
				<div className="border-t border-hairline p-4 space-y-4">
					<div
						role="tablist"
						aria-label="Filter my poems by status"
						className="flex flex-wrap gap-1.5"
					>
						{STATUS_TABS.map((tab) => {
							const selected = statusFilter === tab.value;
							return (
								<button
									key={tab.value}
									type="button"
									role="tab"
									aria-selected={selected}
									onClick={() => setStatusFilter(tab.value)}
									className={[
										"min-h-11 rounded-lg border px-3.5 py-1.5 text-xs font-medium transition-colors",
										selected
											? "border-accent bg-subtle text-accent"
											: "border-hairline bg-canvas text-muted hover:text-ink",
									].join(" ")}
								>
									{tab.label}
								</button>
							);
						})}
					</div>

					{isPending ? (
						<div
							aria-busy="true"
							aria-label="Loading your poems"
							className="space-y-2.5"
						>
							<div className="h-16 animate-pulse rounded-lg bg-subtle" />
							<div className="h-16 animate-pulse rounded-lg bg-subtle" />
						</div>
					) : isError ? (
						<div
							role="alert"
							className="rounded-lg border border-danger/30 bg-canvas p-4"
						>
							<p className="text-xs font-semibold text-danger">
								Could not load your {statusFilter} poems
							</p>
							<p className="mt-1 text-xs text-muted">
								{extractApiErrorMessage(
									error,
									"Unable to load your poems right now.",
								)}
							</p>
							<button
								type="button"
								onClick={() => void refetch()}
								disabled={isFetching}
								className="mt-2.5 inline-flex min-h-11 items-center rounded-lg bg-accent px-3 py-1.5 text-xs font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
							>
								{isFetching ? "Retrying..." : "Retry"}
							</button>
						</div>
					) : poems.length === 0 ? (
						<div className="rounded-lg border border-hairline bg-canvas p-4">
							<p className="text-xs font-medium text-ink">
								No {statusFilter} poems yet.
							</p>
							<p className="mt-1 text-xs text-muted">
								{statusFilter === "draft"
									? "Start writing above and save a draft whenever you are ready."
									: statusFilter === "published"
										? "Publish a draft to see it appear on your profile."
										: "Archived poems remain private here until you re-publish them."}
							</p>
						</div>
					) : (
						<div className="space-y-2.5">
							<ul className="space-y-2">
								{poems.map((poem) => {
									const isCurrent = activePoemId === poem.id;
									const dir = poemDirection(poem.language);
									const dateLabel = formatPoemDate(
										poem.publishedAt ?? poem.updatedAt,
									);
									return (
										<li
											key={poem.id}
											className={[
												"flex flex-wrap items-center justify-between gap-3 rounded-lg border p-3",
												isCurrent
													? "border-accent bg-subtle"
													: "border-hairline bg-canvas",
											].join(" ")}
										>
											<div className="min-w-0 flex-1">
												<p
													lang={poem.language}
													dir={dir}
													className={`bidi-plaintext ${poemTitleFontClass(poem.language)} truncate text-sm font-semibold text-ink`}
												>
													{poem.title}
												</p>
												<p className="mt-0.5 text-xs text-muted">
													<span className="uppercase">{poem.language}</span>
													{dateLabel ? ` · ${dateLabel}` : ""}
												</p>
											</div>
											<div className="flex items-center gap-2">
												<Link
													to={`/write/${poem.id}`}
													className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-3 py-1.5 text-xs font-medium text-ink transition-colors hover:border-accent"
												>
													Edit
												</Link>
												<Link
													to={`/p/${poem.id}`}
													className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-3 py-1.5 text-xs font-medium text-accent transition-colors hover:border-accent"
												>
													View
												</Link>
											</div>
										</li>
									);
								})}
							</ul>

							{hasNextPage && (
								<button
									type="button"
									onClick={() => void fetchNextPage()}
									disabled={isFetchingNextPage}
									className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-3.5 py-2 text-xs font-medium text-ink transition-colors hover:border-accent disabled:opacity-60"
								>
									{isFetchingNextPage ? "Loading more..." : "Load more"}
								</button>
							)}
						</div>
					)}
				</div>
			)}
		</section>
	);
}
