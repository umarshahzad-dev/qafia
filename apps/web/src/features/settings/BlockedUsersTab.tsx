import {
	type BlockedUser,
	type Pagination,
	extractApiErrorMessage,
} from "@qafia/api-client";
import {
	type InfiniteData,
	useInfiniteQuery,
	useQueryClient,
} from "@tanstack/react-query";
import { useState } from "react";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import { formatPoemDate } from "../../shared/poetry";
import { FormAlert } from "../auth/AuthPrimitives";
import { UserAvatar } from "../profile/UserAvatar";
import { invalidateBlockedUserCaches } from "../social/socialUtils";

interface BlockedUsersPageData {
	data: BlockedUser[];
	pagination: Pagination;
}

export function BlockedUsersTab() {
	const apiClient = useApiClient();
	const { user } = useAuth();
	const queryClient = useQueryClient();

	const [unblockingId, setUnblockingId] = useState<string | null>(null);
	const [actionError, setActionError] = useState<string | null>(null);
	const [actionNotice, setActionNotice] = useState<string | null>(null);

	const queryKey = ["blocked-users", user?.id ?? "guest"] as const;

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
	} = useInfiniteQuery<BlockedUsersPageData, unknown>({
		queryKey,
		initialPageParam: undefined as string | undefined,
		queryFn: async ({ pageParam }) => {
			const cursor = typeof pageParam === "string" ? pageParam : undefined;
			const result = await apiClient.GET("/api/v1/users/me/blocks", {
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
					`Unable to load blocked accounts (HTTP ${result.response.status}).`,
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

	async function handleUnblock(target: BlockedUser) {
		if (unblockingId) {
			return;
		}
		setUnblockingId(target.id);
		setActionError(null);
		setActionNotice(null);
		try {
			const result = await apiClient.DELETE("/api/v1/users/{userId}/block", {
				params: { path: { userId: target.id } },
			});
			if (result.error !== undefined) {
				setActionError(
					extractApiErrorMessage(
						result.error,
						`Unable to unblock @${target.username}.`,
					),
				);
				return;
			}
			if (result.response && !result.response.ok) {
				setActionError(
					`Unable to unblock @${target.username} (HTTP ${result.response.status}).`,
				);
				return;
			}

			queryClient.setQueryData<InfiniteData<BlockedUsersPageData>>(
				queryKey,
				(prev) => {
					if (!prev) {
						return prev;
					}
					return {
						...prev,
						pages: prev.pages.map((page) => ({
							...page,
							data: page.data.filter((item) => item.id !== target.id),
						})),
					};
				},
			);
			setActionNotice(`Unblocked @${target.username}.`);
			await invalidateBlockedUserCaches(queryClient, target.username);
		} catch (err) {
			setActionError(
				extractApiErrorMessage(err, `Unable to unblock @${target.username}.`),
			);
		} finally {
			setUnblockingId(null);
		}
	}

	const blockedUsers = data?.pages.flatMap((page) => page.data) ?? [];

	return (
		<section className="rounded-xl border border-hairline bg-surface p-6">
			<h2 className="font-display text-xl font-semibold text-ink">
				Blocked Users
			</h2>
			<p className="mt-1 text-xs text-muted">
				Blocked accounts cannot view your profile, poems, or comments, and their
				content is hidden from you.
			</p>

			<div className="mt-4 space-y-3">
				{actionError && <FormAlert variant="error">{actionError}</FormAlert>}
				{actionNotice && (
					<FormAlert variant="success">{actionNotice}</FormAlert>
				)}
			</div>

			{isPending ? (
				<div
					aria-busy="true"
					aria-label="Loading blocked users"
					className="mt-5 space-y-3"
				>
					<div className="h-16 animate-pulse rounded-xl border border-hairline bg-subtle" />
					<div className="h-16 animate-pulse rounded-xl border border-hairline bg-subtle" />
				</div>
			) : isError ? (
				<div
					role="alert"
					className="mt-5 rounded-xl border border-danger/30 bg-canvas p-5"
				>
					<p className="text-sm font-semibold text-danger">
						Could not load blocked accounts
					</p>
					<p className="mt-1 text-xs text-muted">
						{extractApiErrorMessage(
							error,
							"Unable to load blocked accounts right now. Please try again.",
						)}
					</p>
					<button
						type="button"
						onClick={() => void refetch()}
						disabled={isFetching}
						className="mt-3 inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
					>
						{isFetching ? "Retrying..." : "Retry"}
					</button>
				</div>
			) : blockedUsers.length === 0 ? (
				<div className="mt-5 rounded-xl border border-hairline bg-canvas p-6">
					<p className="text-sm font-medium text-ink">
						You haven&apos;t blocked any accounts.
					</p>
					<p className="mt-1 text-xs text-muted">
						Accounts you block from a poet&apos;s profile will appear here.
					</p>
				</div>
			) : (
				<div className="mt-5 space-y-4">
					<ul className="divide-y divide-hairline rounded-xl border border-hairline bg-canvas">
						{blockedUsers.map((item) => {
							const blockedDate = formatPoemDate(item.blockedAt);
							const isUnblocking = unblockingId === item.id;
							return (
								<li
									key={item.id}
									className="flex flex-wrap items-center justify-between gap-3 p-4"
								>
									<div className="flex min-w-0 items-center gap-3">
										<UserAvatar
											avatarUrl={item.avatarUrl}
											displayName={item.displayName}
											username={item.username}
											sizeClass="h-10 w-10"
											textClass="text-xs"
										/>
										<div className="min-w-0">
											<p className="bidi-plaintext truncate text-sm font-semibold text-ink">
												{item.displayName}
											</p>
											<p className="truncate text-xs text-muted">
												@{item.username}
												{blockedDate ? ` · Blocked ${blockedDate}` : ""}
											</p>
										</div>
									</div>

									<button
										type="button"
										disabled={unblockingId !== null}
										onClick={() => void handleUnblock(item)}
										className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-4 py-2 text-xs font-medium text-ink transition-colors hover:border-accent disabled:opacity-60"
									>
										{isUnblocking ? "Unblocking..." : "Unblock"}
									</button>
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
		</section>
	);
}
