import {
	type LikeState,
	type Poem,
	type RepostState,
	extractApiErrorMessage,
} from "@qafia/api-client";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link } from "react-router";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import {
	type QuerySnapshot,
	SocialGateNotice,
	type SocialGateReason,
	checkVerifiedActionGate,
	restoreQuerySnapshots,
	snapshotQueryPrefixes,
	syncPoemEngagementCaches,
} from "./socialUtils";

export interface PoemEngagementBarProps {
	poem: Poem;
	compact?: boolean;
}

export function PoemEngagementBar({
	poem,
	compact = false,
}: PoemEngagementBarProps) {
	const apiClient = useApiClient();
	const { status, user } = useAuth();
	const queryClient = useQueryClient();

	const [optimisticLike, setOptimisticLike] = useState<{
		fromLiked: boolean;
		fromCount: number;
		isLiked: boolean;
		likesCount: number;
	} | null>(null);
	const [optimisticRepost, setOptimisticRepost] = useState<{
		fromReposted: boolean;
		fromCount: number;
		isReposted: boolean;
		repostsCount: number;
	} | null>(null);
	const [gateReason, setGateReason] = useState<SocialGateReason | null>(null);
	const [errorMessage, setErrorMessage] = useState<string | null>(null);

	const likeMatchesProp =
		optimisticLike !== null &&
		optimisticLike.fromLiked === poem.isLiked &&
		optimisticLike.fromCount === poem.likesCount;
	const isLiked = likeMatchesProp ? optimisticLike.isLiked : poem.isLiked;
	const likesCount = likeMatchesProp
		? optimisticLike.likesCount
		: poem.likesCount;

	const repostMatchesProp =
		optimisticRepost !== null &&
		optimisticRepost.fromReposted === poem.isReposted &&
		optimisticRepost.fromCount === poem.repostsCount;
	const isReposted = repostMatchesProp
		? optimisticRepost.isReposted
		: poem.isReposted;
	const repostsCount = repostMatchesProp
		? optimisticRepost.repostsCount
		: poem.repostsCount;

	const likeMutation = useMutation<
		LikeState,
		unknown,
		boolean,
		{ snapshots: QuerySnapshot }
	>({
		mutationFn: async (nextLiked) => {
			const result = nextLiked
				? await apiClient.POST("/api/v1/poems/{poemId}/like", {
						params: { path: { poemId: poem.id } },
					})
				: await apiClient.DELETE("/api/v1/poems/{poemId}/like", {
						params: { path: { poemId: poem.id } },
					});
			if (result.error !== undefined) {
				throw result.error;
			}
			if (result.response && !result.response.ok) {
				throw new Error(
					`Unable to update like (HTTP ${result.response.status}).`,
				);
			}
			if (!result.data?.data) {
				throw new Error("Like response payload missing.");
			}
			return result.data.data;
		},
		onMutate: (nextLiked) => {
			setErrorMessage(null);
			setGateReason(null);
			const nextCount = Math.max(0, likesCount + (nextLiked ? 1 : -1));
			const snapshots = snapshotQueryPrefixes(queryClient, [
				"poem",
				"user-poems",
				"collection",
				"feed-for-you",
				"feed-following",
				"explore",
				"trending",
				"search",
			]);
			setOptimisticLike({
				fromLiked: poem.isLiked,
				fromCount: poem.likesCount,
				isLiked: nextLiked,
				likesCount: nextCount,
			});
			syncPoemEngagementCaches(queryClient, poem.id, {
				isLiked: nextLiked,
				likesCount: nextCount,
			});
			return { snapshots };
		},
		onSuccess: (data) => {
			setOptimisticLike((prev) => ({
				fromLiked: prev ? prev.fromLiked : poem.isLiked,
				fromCount: prev ? prev.fromCount : poem.likesCount,
				isLiked: data.liked,
				likesCount: data.likesCount,
			}));
			syncPoemEngagementCaches(queryClient, poem.id, {
				isLiked: data.liked,
				likesCount: data.likesCount,
			});
		},
		onError: (err, _nextLiked, context) => {
			setOptimisticLike(null);
			if (context) {
				restoreQuerySnapshots(queryClient, context.snapshots);
			}
			setErrorMessage(
				extractApiErrorMessage(err, "Unable to update poem like."),
			);
		},
	});

	const repostMutation = useMutation<
		RepostState,
		unknown,
		boolean,
		{ snapshots: QuerySnapshot }
	>({
		mutationFn: async (nextReposted) => {
			const result = nextReposted
				? await apiClient.POST("/api/v1/poems/{poemId}/repost", {
						params: { path: { poemId: poem.id } },
					})
				: await apiClient.DELETE("/api/v1/poems/{poemId}/repost", {
						params: { path: { poemId: poem.id } },
					});
			if (result.error !== undefined) {
				throw result.error;
			}
			if (result.response && !result.response.ok) {
				throw new Error(
					`Unable to update repost (HTTP ${result.response.status}).`,
				);
			}
			if (!result.data?.data) {
				throw new Error("Repost response payload missing.");
			}
			return result.data.data;
		},
		onMutate: (nextReposted) => {
			setErrorMessage(null);
			setGateReason(null);
			const nextCount = Math.max(0, repostsCount + (nextReposted ? 1 : -1));
			const snapshots = snapshotQueryPrefixes(queryClient, [
				"poem",
				"user-poems",
				"collection",
				"feed-for-you",
				"feed-following",
				"explore",
				"trending",
				"search",
			]);
			setOptimisticRepost({
				fromReposted: poem.isReposted,
				fromCount: poem.repostsCount,
				isReposted: nextReposted,
				repostsCount: nextCount,
			});
			syncPoemEngagementCaches(queryClient, poem.id, {
				isReposted: nextReposted,
				repostsCount: nextCount,
			});
			return { snapshots };
		},
		onSuccess: (data) => {
			setOptimisticRepost((prev) => ({
				fromReposted: prev ? prev.fromReposted : poem.isReposted,
				fromCount: prev ? prev.fromCount : poem.repostsCount,
				isReposted: data.reposted,
				repostsCount: data.repostsCount,
			}));
			syncPoemEngagementCaches(queryClient, poem.id, {
				isReposted: data.reposted,
				repostsCount: data.repostsCount,
			});
		},
		onError: (err, _nextReposted, context) => {
			setOptimisticRepost(null);
			if (context) {
				restoreQuerySnapshots(queryClient, context.snapshots);
			}
			setErrorMessage(
				extractApiErrorMessage(err, "Unable to update poem repost."),
			);
		},
	});

	if (poem.status !== "published") {
		return null;
	}

	function handleToggleLike() {
		if (likeMutation.isPending) {
			return;
		}
		const gate = checkVerifiedActionGate(status, user, isLiked);
		if (gate) {
			setErrorMessage(null);
			setGateReason(gate);
			return;
		}
		likeMutation.mutate(!isLiked);
	}

	function handleToggleRepost() {
		if (repostMutation.isPending) {
			return;
		}
		const gate = checkVerifiedActionGate(status, user, isReposted);
		if (gate) {
			setErrorMessage(null);
			setGateReason(gate);
			return;
		}
		repostMutation.mutate(!isReposted);
	}

	const buttonPadding = compact ? "px-3 py-1.5 text-xs" : "px-3.5 py-2 text-sm";

	return (
		<div className="space-y-2">
			<div className="flex flex-wrap items-center gap-2">
				<button
					type="button"
					aria-pressed={isLiked}
					aria-label={isLiked ? "Unlike poem" : "Like poem"}
					disabled={likeMutation.isPending}
					onClick={handleToggleLike}
					className={[
						`inline-flex min-h-11 items-center gap-1.5 rounded-lg border font-medium transition-colors disabled:opacity-75 ${buttonPadding}`,
						isLiked
							? "border-accent bg-subtle text-accent"
							: "border-hairline bg-surface text-ink hover:border-accent hover:text-accent",
					].join(" ")}
				>
					<span>{isLiked ? "Liked" : "Like"}</span>
					<span className="tabular-nums text-xs text-muted">{likesCount}</span>
				</button>

				<button
					type="button"
					aria-pressed={isReposted}
					aria-label={isReposted ? "Remove repost" : "Repost poem"}
					disabled={repostMutation.isPending}
					onClick={handleToggleRepost}
					className={[
						`inline-flex min-h-11 items-center gap-1.5 rounded-lg border font-medium transition-colors disabled:opacity-75 ${buttonPadding}`,
						isReposted
							? "border-accent bg-subtle text-accent"
							: "border-hairline bg-surface text-ink hover:border-accent hover:text-accent",
					].join(" ")}
				>
					<span>{isReposted ? "Reposted" : "Repost"}</span>
					<span className="tabular-nums text-xs text-muted">
						{repostsCount}
					</span>
				</button>

				<Link
					to={`/p/${poem.id}#comments`}
					aria-label={`Comments (${poem.commentsCount})`}
					className={`inline-flex min-h-11 items-center gap-1.5 rounded-lg border border-hairline bg-surface font-medium text-ink transition-colors hover:border-accent hover:text-accent ${buttonPadding}`}
				>
					<span>Comments</span>
					<span className="tabular-nums text-xs text-muted">
						{poem.commentsCount}
					</span>
				</Link>
			</div>

			{gateReason && (
				<SocialGateNotice
					reason={gateReason}
					actionLabel="like or repost poems"
					onDismiss={() => setGateReason(null)}
				/>
			)}

			{errorMessage && (
				<p role="alert" className="text-xs text-danger">
					{errorMessage}
				</p>
			)}
		</div>
	);
}
