import {
	type Notification,
	type Pagination,
	extractApiErrorMessage,
} from "@qafia/api-client";
import {
	type InfiniteData,
	useInfiniteQuery,
	useQueryClient,
} from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { Link } from "react-router";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import { useSSE } from "../../app/sse";
import { formatPoemDate } from "../../shared/poetry";
import { FormAlert } from "../auth/AuthPrimitives";
import { UserAvatar } from "../profile/UserAvatar";

interface NotificationsPageData {
	data: Notification[];
	pagination: Pagination;
	unreadCount: number;
}

export function formatRelativeTimestamp(iso: string): string {
	const parsed = new Date(iso);
	if (Number.isNaN(parsed.getTime())) {
		return "";
	}
	const diffSeconds = Math.floor((Date.now() - parsed.getTime()) / 1000);
	if (diffSeconds < 45) {
		return "just now";
	}
	const diffMinutes = Math.floor(diffSeconds / 60);
	if (diffMinutes < 60) {
		return `${diffMinutes}m ago`;
	}
	const diffHours = Math.floor(diffMinutes / 60);
	if (diffHours < 24) {
		return `${diffHours}h ago`;
	}
	const diffDays = Math.floor(diffHours / 24);
	if (diffDays < 30) {
		return `${diffDays}d ago`;
	}
	return formatPoemDate(iso);
}

export function getNotificationTargetHref(item: Notification): string {
	const metadata = item.metadata ?? {};
	switch (item.type) {
		case "poem_liked":
		case "poem_reposted":
			return `/p/${item.targetId}`;
		case "comment_created":
		case "comment_replied":
		case "comment_liked":
			return `/p/${metadata.poemId ?? item.targetId}#comments`;
		case "user_followed":
			return item.actor?.username
				? `/u/${item.actor.username}`
				: "/notifications";
		case "ai_job_completed":
			return metadata.poemId ? `/p/${metadata.poemId}` : "/write";
	}
}

function getNotificationActionText(item: Notification): string {
	const metadata = item.metadata ?? {};
	switch (item.type) {
		case "poem_liked":
			return "liked your poem";
		case "comment_created":
			return "commented on your poem";
		case "comment_replied":
			return "replied to your comment";
		case "comment_liked":
			return "liked your comment";
		case "poem_reposted":
			return "reposted your poem";
		case "user_followed":
			return "started following you";
		case "ai_job_completed":
			if (metadata.jobType === "analysis") {
				return "completed literary analysis for your poem";
			}
			if (metadata.jobType === "generate") {
				return "completed your AI poem draft";
			}
			return "completed your AI job";
	}
}

export function NotificationsPage() {
	const apiClient = useApiClient();
	const queryClient = useQueryClient();
	const { user } = useAuth();
	const { unreadCount, setUnreadCount } = useSSE();

	const [markingId, setMarkingId] = useState<string | null>(null);
	const [markingAll, setMarkingAll] = useState(false);
	const [actionError, setActionError] = useState<string | null>(null);

	const queryKey = ["notifications", user?.id ?? "guest"] as const;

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
	} = useInfiniteQuery<NotificationsPageData, unknown>({
		queryKey,
		enabled: Boolean(user?.id),
		initialPageParam: undefined as string | undefined,
		queryFn: async ({ pageParam }) => {
			const cursor = typeof pageParam === "string" ? pageParam : undefined;
			const result = await apiClient.GET("/api/v1/notifications", {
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
					`Unable to load notifications (HTTP ${result.response.status}).`,
				);
			}
			return {
				data: Array.isArray(result.data?.data) ? result.data.data : [],
				pagination: result.data?.pagination ?? { hasMore: false },
				unreadCount:
					typeof result.data?.unreadCount === "number"
						? result.data.unreadCount
						: 0,
			};
		},
		getNextPageParam: (lastPage) =>
			lastPage.pagination.hasMore ? lastPage.pagination.nextCursor : undefined,
	});

	const serverUnreadCount = data?.pages[0]?.unreadCount;
	useEffect(() => {
		if (typeof serverUnreadCount === "number") {
			setUnreadCount(serverUnreadCount);
		}
	}, [serverUnreadCount, setUnreadCount]);

	async function handleMarkRead(item: Notification) {
		if (item.readAt || markingId === item.id) {
			return;
		}
		setMarkingId(item.id);
		setActionError(null);
		try {
			const result = await apiClient.POST(
				"/api/v1/notifications/{notificationId}/read",
				{
					params: { path: { notificationId: item.id } },
				},
			);
			if (result.error !== undefined) {
				setActionError(
					extractApiErrorMessage(
						result.error,
						"Unable to mark notification as read.",
					),
				);
				return;
			}
			if (result.response && !result.response.ok) {
				setActionError(
					`Unable to mark notification as read (HTTP ${result.response.status}).`,
				);
				return;
			}
			const updated = result.data?.data?.notification;
			const nextUnread = result.data?.data?.unreadCount;
			if (updated) {
				queryClient.setQueryData<InfiniteData<NotificationsPageData>>(
					queryKey,
					(prev) => {
						if (!prev) {
							return prev;
						}
						return {
							...prev,
							pages: prev.pages.map((page, index) => ({
								...page,
								...(index === 0 && typeof nextUnread === "number"
									? { unreadCount: nextUnread }
									: {}),
								data: page.data.map((entry) =>
									entry.id === item.id ? updated : entry,
								),
							})),
						};
					},
				);
			}
			if (typeof nextUnread === "number") {
				setUnreadCount(nextUnread);
			}
		} catch (err) {
			setActionError(
				extractApiErrorMessage(err, "Unable to mark notification as read."),
			);
		} finally {
			setMarkingId(null);
		}
	}

	async function handleMarkAllRead() {
		if (markingAll || unreadCount <= 0) {
			return;
		}
		setMarkingAll(true);
		setActionError(null);
		try {
			const result = await apiClient.POST("/api/v1/notifications/read-all");
			if (result.error !== undefined) {
				setActionError(
					extractApiErrorMessage(
						result.error,
						"Unable to mark all notifications as read.",
					),
				);
				return;
			}
			if (result.response && !result.response.ok) {
				setActionError(
					`Unable to mark all notifications as read (HTTP ${result.response.status}).`,
				);
				return;
			}
			const nextUnread = result.data?.data?.unreadCount ?? 0;
			const nowIso = new Date().toISOString();
			queryClient.setQueryData<InfiniteData<NotificationsPageData>>(
				queryKey,
				(prev) => {
					if (!prev) {
						return prev;
					}
					return {
						...prev,
						pages: prev.pages.map((page, index) => ({
							...page,
							...(index === 0 ? { unreadCount: nextUnread } : {}),
							data: page.data.map((entry) =>
								entry.readAt ? entry : { ...entry, readAt: nowIso },
							),
						})),
					};
				},
			);
			setUnreadCount(nextUnread);
		} catch (err) {
			setActionError(
				extractApiErrorMessage(
					err,
					"Unable to mark all notifications as read.",
				),
			);
		} finally {
			setMarkingAll(false);
		}
	}

	const notifications = data?.pages.flatMap((page) => page.data) ?? [];
	const hasUnread =
		unreadCount > 0 || notifications.some((item) => !item.readAt);

	return (
		<div className="space-y-6">
			<header className="flex flex-wrap items-end justify-between gap-4 border-b border-hairline pb-5">
				<div>
					<p className="text-xs font-semibold uppercase tracking-widest text-accent">
						Activity
					</p>
					<h1 className="mt-2 font-display text-3xl font-semibold tracking-tight text-ink">
						Notifications
					</h1>
					<p className="mt-1 text-sm text-muted">
						Live updates for poem likes, comments, reposts, followers, and AI
						jobs.
					</p>
				</div>

				<div className="flex flex-wrap items-center gap-2">
					<Link
						to="/settings?tab=notifications"
						className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-3.5 py-2 text-xs font-medium text-ink transition-colors hover:border-accent"
					>
						Preferences
					</Link>
					<button
						type="button"
						disabled={!hasUnread || markingAll}
						onClick={() => void handleMarkAllRead()}
						className="inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-xs font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-50"
					>
						{markingAll ? "Marking..." : "Mark all read"}
					</button>
				</div>
			</header>

			{actionError && <FormAlert variant="error">{actionError}</FormAlert>}

			{isPending ? (
				<section
					aria-busy="true"
					aria-label="Loading notifications"
					className="space-y-3"
				>
					<div className="h-20 animate-pulse rounded-xl border border-hairline bg-surface" />
					<div className="h-20 animate-pulse rounded-xl border border-hairline bg-surface" />
					<div className="h-20 animate-pulse rounded-xl border border-hairline bg-surface" />
				</section>
			) : isError ? (
				<section
					role="alert"
					className="rounded-xl border border-danger/30 bg-surface p-6"
				>
					<h2 className="text-base font-semibold text-danger">
						Could not load notifications
					</h2>
					<p className="mt-1.5 text-sm text-muted">
						{extractApiErrorMessage(
							error,
							"Unable to load notifications right now. Please try again.",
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
				</section>
			) : notifications.length === 0 ? (
				<section className="rounded-xl border border-hairline bg-surface p-6 sm:p-8">
					<p className="text-base font-medium text-ink">
						No notifications yet.
					</p>
					<p className="mt-1 text-sm text-muted">
						When poets interact with your verses or AI tasks finish, updates
						appear here.
					</p>
					<Link
						to="/explore"
						className="mt-4 inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90"
					>
						Explore poems
					</Link>
				</section>
			) : (
				<div className="space-y-4">
					<ul className="space-y-2.5">
						{notifications.map((item) => {
							const actor = item.actor ?? null;
							const isUnread = !item.readAt;
							const targetHref = getNotificationTargetHref(item);
							const actionText = getNotificationActionText(item);
							const relativeTime = formatRelativeTimestamp(item.createdAt);
							const poemTitle = item.metadata?.poemTitle;
							const isAI = item.type === "ai_job_completed" || actor === null;

							return (
								<li
									key={item.id}
									className={[
										"rounded-xl border p-4 transition-colors",
										isUnread
											? "border-accent/45 bg-subtle"
											: "border-hairline bg-surface",
									].join(" ")}
								>
									<div className="flex flex-wrap items-start justify-between gap-3">
										<div className="flex min-w-0 flex-1 items-start gap-3">
											{isAI ? (
												<div
													aria-hidden="true"
													className="inline-flex h-10 w-10 shrink-0 items-center justify-center rounded-full border border-accent/30 bg-surface text-xs font-semibold text-accent"
												>
													AI
												</div>
											) : (
												<UserAvatar
													avatarUrl={actor.avatarUrl ?? null}
													displayName={actor.displayName}
													username={actor.username}
													sizeClass="h-10 w-10"
													textClass="text-xs"
												/>
											)}

											<div className="min-w-0 flex-1">
												<div className="flex flex-wrap items-center gap-2">
													{isUnread && (
														<span className="inline-flex items-center gap-1 rounded-full border border-accent/30 bg-surface px-2 py-0.5 text-[11px] font-semibold text-accent">
															<span
																aria-hidden="true"
																className="h-1.5 w-1.5 rounded-full bg-accent"
															/>
															Unread
														</span>
													)}
													{relativeTime && (
														<time
															dateTime={item.createdAt}
															className="text-xs text-muted"
														>
															{relativeTime}
														</time>
													)}
												</div>

												<p
													className={[
														"mt-1 text-sm text-ink",
														isUnread ? "font-semibold" : "font-normal",
													].join(" ")}
												>
													{isAI ? (
														<span className="font-semibold text-accent">
															Qafia AI
														</span>
													) : (
														<>
															<span className="bidi-plaintext font-semibold">
																{actor.displayName}
															</span>{" "}
															<span className="text-xs text-muted">
																@{actor.username}
															</span>
														</>
													)}{" "}
													<span>{actionText}</span>
												</p>

												{poemTitle && (
													<p className="bidi-plaintext mt-1 truncate text-xs text-muted">
														“{poemTitle}”
													</p>
												)}

												<div className="mt-2.5 flex flex-wrap items-center gap-3">
													<Link
														to={targetHref}
														onClick={() => {
															if (isUnread) {
																void handleMarkRead(item);
															}
														}}
														className="inline-flex min-h-11 items-center text-xs font-semibold text-accent underline decoration-hairline underline-offset-4 hover:opacity-85"
													>
														{item.type === "user_followed"
															? "View profile"
															: item.type === "ai_job_completed" &&
																	!item.metadata?.poemId
																? "Open editor"
																: "Open"}
													</Link>

													{isUnread && (
														<button
															type="button"
															disabled={markingId === item.id}
															onClick={() => void handleMarkRead(item)}
															className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-3 py-1.5 text-xs font-medium text-ink transition-colors hover:border-accent disabled:opacity-60"
														>
															{markingId === item.id
																? "Marking..."
																: "Mark read"}
														</button>
													)}
												</div>
											</div>
										</div>
									</div>
								</li>
							);
						})}
					</ul>

					{hasNextPage && (
						<div>
							<button
								type="button"
								onClick={() => void fetchNextPage()}
								disabled={isFetchingNextPage}
								className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-sm font-medium text-ink transition-colors hover:border-accent disabled:opacity-60"
							>
								{isFetchingNextPage ? "Loading more..." : "Load more"}
							</button>
						</div>
					)}
				</div>
			)}
		</div>
	);
}
