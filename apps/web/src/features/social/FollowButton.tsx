import { type FollowState, extractApiErrorMessage } from "@qafia/api-client";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import {
	type QuerySnapshot,
	SocialGateNotice,
	type SocialGateReason,
	checkVerifiedActionGate,
	restoreQuerySnapshots,
	snapshotQueryPrefixes,
	syncFollowCaches,
} from "./socialUtils";

export interface FollowButtonProps {
	userId: string;
	username: string;
	isFollowing: boolean;
	compact?: boolean;
	onSuccess?: (state: FollowState) => void;
}

export function FollowButton({
	userId,
	username,
	isFollowing,
	compact = false,
	onSuccess,
}: FollowButtonProps) {
	const apiClient = useApiClient();
	const { status, user } = useAuth();
	const queryClient = useQueryClient();

	const [optimistic, setOptimistic] = useState<{
		from: boolean;
		to: boolean;
	} | null>(null);
	const [gateReason, setGateReason] = useState<SocialGateReason | null>(null);
	const [errorMessage, setErrorMessage] = useState<string | null>(null);

	const effectiveFollowing =
		optimistic && optimistic.from === isFollowing ? optimistic.to : isFollowing;

	const mutation = useMutation<
		FollowState,
		unknown,
		boolean,
		{ snapshots: QuerySnapshot; previousFollowing: boolean }
	>({
		mutationFn: async (nextFollowing) => {
			const result = nextFollowing
				? await apiClient.POST("/api/v1/users/{userId}/follow", {
						params: { path: { userId } },
					})
				: await apiClient.DELETE("/api/v1/users/{userId}/follow", {
						params: { path: { userId } },
					});
			if (result.error !== undefined) {
				throw result.error;
			}
			if (result.response && !result.response.ok) {
				throw new Error(
					`Unable to update follow state (HTTP ${result.response.status}).`,
				);
			}
			if (!result.data?.data) {
				throw new Error("Follow response payload missing.");
			}
			return result.data.data;
		},
		onMutate: (nextFollowing) => {
			setErrorMessage(null);
			setGateReason(null);
			const previousFollowing = effectiveFollowing;
			void queryClient.cancelQueries({
				queryKey: ["profile", username.trim().toLowerCase()],
			});
			const snapshots = snapshotQueryPrefixes(queryClient, [
				"profile",
				"poem",
				"follow-list",
				"collection",
				"feed-for-you",
				"feed-following",
				"explore",
				"writers",
				"search",
			]);
			setOptimistic({ from: isFollowing, to: nextFollowing });
			syncFollowCaches(queryClient, userId, username, nextFollowing);
			return { snapshots, previousFollowing };
		},
		onSuccess: (data) => {
			setOptimistic((prev) =>
				prev
					? { ...prev, to: data.following }
					: { from: isFollowing, to: data.following },
			);
			syncFollowCaches(
				queryClient,
				userId,
				username,
				data.following,
				data.followersCount,
			);
			onSuccess?.(data);
		},
		onError: (err, _nextFollowing, context) => {
			setOptimistic(null);
			if (context) {
				restoreQuerySnapshots(queryClient, context.snapshots);
			}
			setErrorMessage(
				extractApiErrorMessage(err, "Unable to update follow status."),
			);
		},
	});

	if (status === "authenticated" && user?.id === userId) {
		return null;
	}

	function handleClick() {
		if (mutation.isPending) {
			return;
		}
		const gate = checkVerifiedActionGate(status, user, effectiveFollowing);
		if (gate) {
			setErrorMessage(null);
			setGateReason(gate);
			return;
		}
		mutation.mutate(!effectiveFollowing);
	}

	return (
		<div className="inline-flex flex-col items-end gap-1.5">
			<button
				type="button"
				aria-pressed={effectiveFollowing}
				aria-label={
					effectiveFollowing ? `Unfollow @${username}` : `Follow @${username}`
				}
				disabled={mutation.isPending}
				onClick={handleClick}
				className={[
					"inline-flex min-h-11 items-center justify-center rounded-lg border font-medium transition-colors disabled:opacity-75",
					compact ? "px-3 py-1.5 text-xs" : "px-4 py-2 text-sm",
					effectiveFollowing
						? "border-accent bg-subtle text-accent hover:border-danger hover:text-danger"
						: "border-accent bg-accent text-surface hover:opacity-90",
				].join(" ")}
			>
				{effectiveFollowing ? "Following" : "Follow"}
			</button>

			{gateReason && (
				<SocialGateNotice
					reason={gateReason}
					actionLabel={`follow @${username}`}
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
