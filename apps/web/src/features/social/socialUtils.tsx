import type {
	CollectionDetail,
	Pagination,
	Poem,
	PrivateUser,
	PublicProfile,
	UserSummary,
} from "@qafia/api-client";
import type {
	InfiniteData,
	QueryClient,
	QueryKey,
} from "@tanstack/react-query";
import { Link, useLocation } from "react-router";
import type { AuthStatus } from "../../app/auth";

export type SocialGateReason = "guest" | "unverified";

export type QuerySnapshot = Array<[QueryKey, unknown]>;

export function checkVerifiedActionGate(
	status: AuthStatus,
	user: PrivateUser | null,
	allowUnverifiedUndo = false,
): SocialGateReason | null {
	if (status !== "authenticated" || !user) {
		return "guest";
	}
	if (!allowUnverifiedUndo && !user.emailVerified) {
		return "unverified";
	}
	return null;
}

export function SocialGateNotice({
	reason,
	actionLabel = "interact",
	onDismiss,
}: {
	reason: SocialGateReason;
	actionLabel?: string;
	onDismiss?: () => void;
}) {
	const location = useLocation();
	const nextPath = `${location.pathname}${location.search}`;
	const loginTo = `/login?next=${encodeURIComponent(nextPath)}`;

	if (reason === "guest") {
		return (
			<output className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-hairline bg-subtle px-3 py-2 text-xs text-ink">
				<span>
					Sign in to {actionLabel}.{" "}
					<Link
						to={loginTo}
						state={{ from: location }}
						className="font-semibold text-accent underline underline-offset-2"
					>
						Sign in
					</Link>
				</span>
				{onDismiss && (
					<button
						type="button"
						onClick={onDismiss}
						aria-label="Dismiss notice"
						className="min-h-11 px-2 text-xs font-medium text-muted hover:text-ink"
					>
						Dismiss
					</button>
				)}
			</output>
		);
	}

	return (
		<output className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-warning/40 bg-subtle px-3 py-2 text-xs text-warning">
			<span>
				Verify your email address to {actionLabel}.{" "}
				<Link
					to="/settings?tab=security"
					className="font-semibold underline underline-offset-2"
				>
					Verify email
				</Link>
			</span>
			{onDismiss && (
				<button
					type="button"
					onClick={onDismiss}
					aria-label="Dismiss notice"
					className="min-h-11 px-2 text-xs font-medium text-warning hover:opacity-80"
				>
					Dismiss
				</button>
			)}
		</output>
	);
}

export function snapshotQueryPrefixes(
	queryClient: QueryClient,
	prefixes: readonly string[],
): QuerySnapshot {
	const snapshots: QuerySnapshot = [];
	for (const prefix of prefixes) {
		snapshots.push(...queryClient.getQueriesData({ queryKey: [prefix] }));
	}
	return snapshots;
}

export function restoreQuerySnapshots(
	queryClient: QueryClient,
	snapshots: QuerySnapshot,
): void {
	for (const [key, data] of snapshots) {
		queryClient.setQueryData(key, data);
	}
}

export function syncFollowCaches(
	queryClient: QueryClient,
	targetUserId: string,
	targetUsername: string,
	nextFollowing: boolean,
	exactFollowersCount?: number,
): void {
	const normalizedUsername = targetUsername.trim().toLowerCase();

	if (normalizedUsername) {
		queryClient.setQueriesData<PublicProfile>(
			{ queryKey: ["profile", normalizedUsername] },
			(prev) => {
				if (!prev) {
					return prev;
				}
				const delta =
					prev.isFollowing === nextFollowing ? 0 : nextFollowing ? 1 : -1;
				return {
					...prev,
					isFollowing: nextFollowing,
					followersCount:
						exactFollowersCount ?? Math.max(0, prev.followersCount + delta),
				};
			},
		);
	}

	queryClient.setQueriesData<Poem>({ queryKey: ["poem"] }, (prev) => {
		if (!prev || prev.author.id !== targetUserId) {
			return prev;
		}
		return {
			...prev,
			author: {
				...prev.author,
				isFollowing: nextFollowing,
			},
		};
	});

	queryClient.setQueriesData<
		InfiniteData<{ data: UserSummary[]; pagination: Pagination }>
	>({ queryKey: ["follow-list"] }, (prev) => {
		if (!prev) {
			return prev;
		}
		return {
			...prev,
			pages: prev.pages.map((page) => ({
				...page,
				data: page.data.map((item) =>
					item.id === targetUserId
						? { ...item, isFollowing: nextFollowing }
						: item,
				),
			})),
		};
	});

	queryClient.setQueriesData<
		InfiniteData<{ data: CollectionDetail; pagination: Pagination }>
	>({ queryKey: ["collection"] }, (prev) => {
		if (!prev) {
			return prev;
		}
		return {
			...prev,
			pages: prev.pages.map((page) => {
				const ownerMatches = page.data.collection.owner.id === targetUserId;
				return {
					...page,
					data: {
						...page.data,
						collection: ownerMatches
							? {
									...page.data.collection,
									owner: {
										...page.data.collection.owner,
										isFollowing: nextFollowing,
									},
								}
							: page.data.collection,
						poems: (page.data.poems ?? []).map((poem) =>
							poem.author.id === targetUserId
								? {
										...poem,
										author: { ...poem.author, isFollowing: nextFollowing },
									}
								: poem,
						),
					},
				};
			}),
		};
	});
}

export type PoemEngagementPatch = Partial<
	Pick<
		Poem,
		"isLiked" | "likesCount" | "isReposted" | "repostsCount" | "commentsCount"
	>
>;

export function syncPoemEngagementCaches(
	queryClient: QueryClient,
	poemId: string,
	patch: PoemEngagementPatch,
): void {
	queryClient.setQueriesData<Poem>({ queryKey: ["poem", poemId] }, (prev) =>
		prev ? { ...prev, ...patch } : prev,
	);

	queryClient.setQueriesData<
		InfiniteData<{ data: Poem[]; pagination: Pagination }>
	>({ queryKey: ["user-poems"] }, (prev) => {
		if (!prev) {
			return prev;
		}
		return {
			...prev,
			pages: prev.pages.map((page) => ({
				...page,
				data: page.data.map((item) =>
					item.id === poemId ? { ...item, ...patch } : item,
				),
			})),
		};
	});

	queryClient.setQueriesData<
		InfiniteData<{ data: CollectionDetail; pagination: Pagination }>
	>({ queryKey: ["collection"] }, (prev) => {
		if (!prev) {
			return prev;
		}
		return {
			...prev,
			pages: prev.pages.map((page) => ({
				...page,
				data: {
					...page.data,
					poems: (page.data.poems ?? []).map((item) =>
						item.id === poemId ? { ...item, ...patch } : item,
					),
				},
			})),
		};
	});
}

export async function invalidateBlockedUserCaches(
	queryClient: QueryClient,
	username?: string,
): Promise<void> {
	const tasks: Array<Promise<void>> = [
		queryClient.invalidateQueries({ queryKey: ["profile"] }),
		queryClient.invalidateQueries({ queryKey: ["poem"] }),
		queryClient.invalidateQueries({ queryKey: ["user-poems"] }),
		queryClient.invalidateQueries({ queryKey: ["user-collections"] }),
		queryClient.invalidateQueries({ queryKey: ["collection"] }),
		queryClient.invalidateQueries({ queryKey: ["comments"] }),
		queryClient.invalidateQueries({ queryKey: ["comment-replies"] }),
		queryClient.invalidateQueries({ queryKey: ["follow-list"] }),
		queryClient.invalidateQueries({ queryKey: ["blocked-users"] }),
	];
	if (username) {
		tasks.push(
			queryClient.invalidateQueries({
				queryKey: ["profile", username.trim().toLowerCase()],
			}),
		);
	}
	await Promise.all(tasks);
}
