import {
	type Pagination,
	type UserSummary,
	extractApiErrorMessage,
} from "@qafia/api-client";
import { useInfiniteQuery } from "@tanstack/react-query";
import { Link } from "react-router";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import { UserAvatar } from "../profile/UserAvatar";
import { FollowButton } from "./FollowButton";
import { ModalFrame } from "./ModalFrame";

export type FollowListMode = "followers" | "following";

interface FollowListPageData {
	data: UserSummary[];
	pagination: Pagination;
}

export interface FollowListModalProps {
	username: string;
	displayName: string;
	mode: FollowListMode;
	onClose: () => void;
}

export function FollowListModal({
	username,
	displayName,
	mode,
	onClose,
}: FollowListModalProps) {
	const apiClient = useApiClient();
	const { user } = useAuth();
	const normalizedUsername = username.trim().toLowerCase();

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
	} = useInfiniteQuery<FollowListPageData, unknown>({
		queryKey: ["follow-list", mode, normalizedUsername, user?.id ?? "guest"],
		enabled: normalizedUsername.length > 0,
		initialPageParam: undefined as string | undefined,
		queryFn: async ({ pageParam }) => {
			const cursor = typeof pageParam === "string" ? pageParam : undefined;
			const path =
				mode === "followers"
					? "/api/v1/users/{username}/followers"
					: "/api/v1/users/{username}/following";
			const result = await apiClient.GET(path, {
				params: {
					path: { username: normalizedUsername },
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
					`Unable to load ${mode} (HTTP ${result.response.status}).`,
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

	const users = data?.pages.flatMap((page) => page.data) ?? [];
	const title =
		mode === "followers"
			? `Followers of ${displayName}`
			: `Following by ${displayName}`;

	return (
		<ModalFrame title={title} onClose={onClose}>
			{isPending ? (
				<div
					aria-busy="true"
					aria-label={`Loading ${mode}`}
					className="space-y-3"
				>
					<div className="h-16 animate-pulse rounded-lg border border-hairline bg-subtle" />
					<div className="h-16 animate-pulse rounded-lg border border-hairline bg-subtle" />
					<div className="h-16 animate-pulse rounded-lg border border-hairline bg-subtle" />
				</div>
			) : isError ? (
				<div
					role="alert"
					className="rounded-xl border border-danger/30 bg-canvas p-5"
				>
					<p className="text-sm font-semibold text-danger">
						Could not load {mode}
					</p>
					<p className="mt-1 text-xs text-muted">
						{extractApiErrorMessage(
							error,
							`Unable to load ${mode} right now. Please try again.`,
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
			) : users.length === 0 ? (
				<div className="rounded-xl border border-hairline bg-canvas p-6 text-center">
					<p className="text-sm font-medium text-ink">
						{mode === "followers"
							? `@${normalizedUsername} has no followers yet.`
							: `@${normalizedUsername} is not following anyone yet.`}
					</p>
				</div>
			) : (
				<div className="space-y-4">
					<ul className="divide-y divide-hairline rounded-xl border border-hairline bg-canvas">
						{users.map((item) => (
							<li
								key={item.id}
								className="flex items-start justify-between gap-3 p-4"
							>
								<Link
									to={`/u/${item.username}`}
									onClick={onClose}
									className="flex min-w-0 flex-1 items-start gap-3 text-ink hover:text-accent"
								>
									<UserAvatar
										avatarUrl={item.avatarUrl}
										displayName={item.displayName}
										username={item.username}
										sizeClass="h-10 w-10"
										textClass="text-xs"
									/>
									<span className="min-w-0 flex-1">
										<span className="bidi-plaintext block truncate text-sm font-semibold">
											{item.displayName}
										</span>
										<span className="block truncate text-xs text-muted">
											@{item.username}
										</span>
										{item.bio && (
											<span className="bidi-plaintext mt-1 line-clamp-2 block text-xs text-muted">
												{item.bio}
											</span>
										)}
									</span>
								</Link>

								<FollowButton
									userId={item.id}
									username={item.username}
									isFollowing={item.isFollowing}
									compact
								/>
							</li>
						))}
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
		</ModalFrame>
	);
}
