import {
	type Comment,
	type CommentUser,
	type LikeState,
	type Pagination,
	extractApiErrorDetail,
	extractApiErrorMessage,
} from "@qafia/api-client";
import {
	type InfiniteData,
	useInfiniteQuery,
	useMutation,
	useQueryClient,
} from "@tanstack/react-query";
import { type FormEvent, useId, useState } from "react";
import { Link } from "react-router";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import { formatPoemDate } from "../../shared/poetry";
import { FieldError, FormAlert, INPUT_CLASS } from "../auth/AuthPrimitives";
import { UserAvatar } from "../profile/UserAvatar";
import { ReportModal } from "./ReportModal";
import {
	type QuerySnapshot,
	SocialGateNotice,
	type SocialGateReason,
	checkVerifiedActionGate,
	restoreQuerySnapshots,
	snapshotQueryPrefixes,
	syncPoemEngagementCaches,
} from "./socialUtils";

export const MAX_COMMENT_LENGTH = 1000;

export interface CommentListPageData {
	data: Comment[];
	pagination: Pagination;
}

function getOptionalCommentUser(
	value: CommentUser | null | undefined,
): CommentUser | null {
	if (!value || typeof value !== "object" || !value.id || !value.username) {
		return null;
	}
	return value;
}

function updateCommentInPages(
	queryClient: ReturnType<typeof useQueryClient>,
	queryKeyPrefix: readonly unknown[],
	commentId: string,
	updater: (comment: Comment) => Comment | null,
) {
	queryClient.setQueriesData<InfiniteData<CommentListPageData>>(
		{ queryKey: queryKeyPrefix },
		(prev) => {
			if (!prev) {
				return prev;
			}
			return {
				...prev,
				pages: prev.pages.map((page) => ({
					...page,
					data: page.data
						.map((item) => (item.id === commentId ? updater(item) : item))
						.filter((item): item is Comment => item !== null),
				})),
			};
		},
	);
}

export interface CommentItemProps {
	comment: Comment;
	poemId: string;
	poemAuthorId: string;
	currentPoemCommentsCount: number;
	rootParentId?: string;
	onReplyCreated?: (reply: Comment, rootParentId: string) => void;
}

export function CommentItem({
	comment,
	poemId,
	poemAuthorId,
	currentPoemCommentsCount,
	rootParentId,
	onReplyCreated,
}: CommentItemProps) {
	const apiClient = useApiClient();
	const { status, user } = useAuth();
	const queryClient = useQueryClient();

	const effectiveRootId = rootParentId ?? comment.parentId ?? comment.id;
	const isReply = comment.parentId !== null;
	const author = comment.isDeletedAuthor
		? null
		: getOptionalCommentUser(comment.author);
	const replyToUser = getOptionalCommentUser(comment.replyToUser);

	const isCommentOwner =
		status === "authenticated" && Boolean(author) && user?.id === author?.id;
	const isPoemAuthor = status === "authenticated" && user?.id === poemAuthorId;
	const canEdit = isCommentOwner && !comment.isDeletedAuthor;
	const canDelete =
		(isCommentOwner || isPoemAuthor) && !comment.isDeletedAuthor;
	const canReport =
		!isCommentOwner && !comment.isDeletedAuthor && Boolean(author);

	const [optimisticLike, setOptimisticLike] = useState<{
		fromLiked: boolean;
		fromCount: number;
		isLiked: boolean;
		likesCount: number;
	} | null>(null);
	const [gateReason, setGateReason] = useState<SocialGateReason | null>(null);
	const [gateActionLabel, setGateActionLabel] = useState("interact");
	const [actionError, setActionError] = useState<string | null>(null);

	const [showReplyForm, setShowReplyForm] = useState(false);
	const [replyContent, setReplyContent] = useState("");
	const [replyError, setReplyError] = useState<string | null>(null);
	const [submittingReply, setSubmittingReply] = useState(false);

	const [editing, setEditing] = useState(false);
	const [editContent, setEditContent] = useState(comment.content);
	const [editError, setEditError] = useState<string | null>(null);
	const [savingEdit, setSavingEdit] = useState(false);
	const [savedEdit, setSavedEdit] = useState<{
		fromUpdatedAt: string;
		comment: Comment;
	} | null>(null);

	const activeComment =
		savedEdit && savedEdit.fromUpdatedAt === comment.updatedAt
			? savedEdit.comment
			: comment;
	const isEdited =
		!activeComment.isDeletedAuthor &&
		activeComment.updatedAt !== activeComment.createdAt;

	const [confirmingDelete, setConfirmingDelete] = useState(false);
	const [deleting, setDeleting] = useState(false);

	const [showReportModal, setShowReportModal] = useState(false);
	const [repliesExpanded, setRepliesExpanded] = useState(false);

	const replyInputId = useId();
	const replyErrorId = useId();
	const editInputId = useId();
	const editErrorId = useId();

	const likeMatchesProp =
		optimisticLike !== null &&
		optimisticLike.fromLiked === comment.isLiked &&
		optimisticLike.fromCount === comment.likesCount;
	const isLiked = likeMatchesProp ? optimisticLike.isLiked : comment.isLiked;
	const likesCount = likeMatchesProp
		? optimisticLike.likesCount
		: comment.likesCount;

	const likeMutation = useMutation<
		LikeState,
		unknown,
		boolean,
		{ snapshots: QuerySnapshot }
	>({
		mutationFn: async (nextLiked) => {
			const result = nextLiked
				? await apiClient.POST("/api/v1/comments/{commentId}/like", {
						params: { path: { commentId: comment.id } },
					})
				: await apiClient.DELETE("/api/v1/comments/{commentId}/like", {
						params: { path: { commentId: comment.id } },
					});
			if (result.error !== undefined) {
				throw result.error;
			}
			if (result.response && !result.response.ok) {
				throw new Error(
					`Unable to update comment like (HTTP ${result.response.status}).`,
				);
			}
			if (!result.data?.data) {
				throw new Error("Comment like payload missing.");
			}
			return result.data.data;
		},
		onMutate: (nextLiked) => {
			setActionError(null);
			setGateReason(null);
			const nextCount = Math.max(0, likesCount + (nextLiked ? 1 : -1));
			const snapshots = snapshotQueryPrefixes(queryClient, [
				"comments",
				"comment-replies",
			]);
			setOptimisticLike({
				fromLiked: comment.isLiked,
				fromCount: comment.likesCount,
				isLiked: nextLiked,
				likesCount: nextCount,
			});
			const patch = (item: Comment): Comment => ({
				...item,
				isLiked: nextLiked,
				likesCount: nextCount,
			});
			updateCommentInPages(
				queryClient,
				isReply ? ["comment-replies", effectiveRootId] : ["comments", poemId],
				comment.id,
				patch,
			);
			return { snapshots };
		},
		onSuccess: (data) => {
			setOptimisticLike((prev) => ({
				fromLiked: prev ? prev.fromLiked : comment.isLiked,
				fromCount: prev ? prev.fromCount : comment.likesCount,
				isLiked: data.liked,
				likesCount: data.likesCount,
			}));
			updateCommentInPages(
				queryClient,
				isReply ? ["comment-replies", effectiveRootId] : ["comments", poemId],
				comment.id,
				(item) => ({
					...item,
					isLiked: data.liked,
					likesCount: data.likesCount,
				}),
			);
		},
		onError: (err, _nextLiked, context) => {
			setOptimisticLike(null);
			if (context) {
				restoreQuerySnapshots(queryClient, context.snapshots);
			}
			setActionError(
				extractApiErrorMessage(err, "Unable to update comment like."),
			);
		},
	});

	const repliesQuery = useInfiniteQuery<CommentListPageData, unknown>({
		queryKey: ["comment-replies", comment.id, user?.id ?? "guest"],
		enabled: !isReply && repliesExpanded,
		initialPageParam: undefined as string | undefined,
		queryFn: async ({ pageParam }) => {
			const cursor = typeof pageParam === "string" ? pageParam : undefined;
			const result = await apiClient.GET(
				"/api/v1/comments/{commentId}/replies",
				{
					params: {
						path: { commentId: comment.id },
						query: {
							limit: 20,
							...(cursor ? { cursor } : {}),
						},
					},
				},
			);
			if (result.error !== undefined) {
				throw result.error;
			}
			if (result.response && !result.response.ok) {
				throw new Error(
					`Unable to load replies (HTTP ${result.response.status}).`,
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

	function handleToggleLike() {
		if (likeMutation.isPending) {
			return;
		}
		const gate = checkVerifiedActionGate(status, user, isLiked);
		if (gate) {
			setActionError(null);
			setGateActionLabel("like comments");
			setGateReason(gate);
			return;
		}
		likeMutation.mutate(!isLiked);
	}

	function handleOpenReply() {
		const gate = checkVerifiedActionGate(status, user, false);
		if (gate) {
			setActionError(null);
			setGateActionLabel("reply to comments");
			setGateReason(gate);
			return;
		}
		setGateReason(null);
		setReplyError(null);
		setShowReplyForm((prev) => !prev);
	}

	function handleOpenReport() {
		const gate = checkVerifiedActionGate(status, user, false);
		if (gate) {
			setActionError(null);
			setGateActionLabel("report comments");
			setGateReason(gate);
			return;
		}
		setGateReason(null);
		setShowReportModal(true);
	}

	async function handleReplySubmit(event: FormEvent<HTMLFormElement>) {
		event.preventDefault();
		if (submittingReply) {
			return;
		}
		const trimmed = replyContent.trim();
		if (!trimmed) {
			setReplyError("Enter a reply before submitting.");
			return;
		}
		if (trimmed.length > MAX_COMMENT_LENGTH) {
			setReplyError(`Reply must be ${MAX_COMMENT_LENGTH} characters or fewer.`);
			return;
		}

		setSubmittingReply(true);
		setReplyError(null);
		try {
			const result = await apiClient.POST("/api/v1/poems/{poemId}/comments", {
				params: { path: { poemId } },
				body: {
					content: trimmed,
					parentId: comment.id,
				},
			});
			if (result.error !== undefined) {
				const detail = extractApiErrorDetail(
					result.error,
					"Unable to post reply.",
				);
				setReplyError(detail.fields?.content?.[0] ?? detail.message);
				return;
			}
			if (result.response && !result.response.ok) {
				setReplyError(`Unable to post reply (HTTP ${result.response.status}).`);
				return;
			}
			if (!result.data?.data) {
				setReplyError("Reply payload missing.");
				return;
			}
			const createdReply = result.data.data;
			setReplyContent("");
			setShowReplyForm(false);

			if (!isReply) {
				setRepliesExpanded(true);
			}
			onReplyCreated?.(createdReply, effectiveRootId);
		} catch (err) {
			setReplyError(extractApiErrorMessage(err, "Unable to post reply."));
		} finally {
			setSubmittingReply(false);
		}
	}

	async function handleEditSubmit(event: FormEvent<HTMLFormElement>) {
		event.preventDefault();
		if (savingEdit) {
			return;
		}
		const trimmed = editContent.trim();
		if (!trimmed) {
			setEditError("Comment cannot be empty.");
			return;
		}
		if (trimmed.length > MAX_COMMENT_LENGTH) {
			setEditError(
				`Comment must be ${MAX_COMMENT_LENGTH} characters or fewer.`,
			);
			return;
		}

		setSavingEdit(true);
		setEditError(null);
		try {
			const result = await apiClient.PATCH("/api/v1/comments/{commentId}", {
				params: { path: { commentId: comment.id } },
				body: { content: trimmed },
			});
			if (result.error !== undefined) {
				const detail = extractApiErrorDetail(
					result.error,
					"Unable to update comment.",
				);
				setEditError(detail.fields?.content?.[0] ?? detail.message);
				return;
			}
			if (result.response && !result.response.ok) {
				setEditError(
					`Unable to update comment (HTTP ${result.response.status}).`,
				);
				return;
			}
			if (!result.data?.data) {
				setEditError("Updated comment payload missing.");
				return;
			}
			const updated = result.data.data;
			setSavedEdit({
				fromUpdatedAt: comment.updatedAt,
				comment: updated,
			});
			updateCommentInPages(
				queryClient,
				isReply ? ["comment-replies", effectiveRootId] : ["comments", poemId],
				comment.id,
				() => updated,
			);
			setEditing(false);
		} catch (err) {
			setEditError(extractApiErrorMessage(err, "Unable to update comment."));
		} finally {
			setSavingEdit(false);
		}
	}

	async function handleDeleteConfirm() {
		if (deleting) {
			return;
		}
		setDeleting(true);
		setActionError(null);
		try {
			const result = await apiClient.DELETE("/api/v1/comments/{commentId}", {
				params: { path: { commentId: comment.id } },
			});
			if (result.error !== undefined) {
				setActionError(
					extractApiErrorMessage(result.error, "Unable to delete comment."),
				);
				return;
			}
			if (result.response && !result.response.ok) {
				setActionError(
					`Unable to delete comment (HTTP ${result.response.status}).`,
				);
				return;
			}

			setConfirmingDelete(false);

			if (!isReply && comment.repliesCount > 0) {
				updateCommentInPages(
					queryClient,
					["comments", poemId],
					comment.id,
					(item) => ({
						...item,
						isDeletedAuthor: true,
						content: "[deleted]",
						likesCount: 0,
						isLiked: false,
					}),
				);
				return;
			}

			if (isReply) {
				updateCommentInPages(
					queryClient,
					["comment-replies", effectiveRootId],
					comment.id,
					() => null,
				);
				updateCommentInPages(
					queryClient,
					["comments", poemId],
					effectiveRootId,
					(parent) => ({
						...parent,
						repliesCount: Math.max(0, parent.repliesCount - 1),
					}),
				);
			} else {
				updateCommentInPages(
					queryClient,
					["comments", poemId],
					comment.id,
					() => null,
				);
			}

			syncPoemEngagementCaches(queryClient, poemId, {
				commentsCount: Math.max(0, currentPoemCommentsCount - 1),
			});
		} catch (err) {
			setActionError(extractApiErrorMessage(err, "Unable to delete comment."));
		} finally {
			setDeleting(false);
		}
	}

	function handleNestedReplyCreated(
		createdReply: Comment,
		targetRootId: string,
	) {
		updateCommentInPages(
			queryClient,
			["comments", poemId],
			targetRootId,
			(parent) => ({
				...parent,
				repliesCount: parent.repliesCount + 1,
			}),
		);

		queryClient.setQueriesData<InfiniteData<CommentListPageData>>(
			{ queryKey: ["comment-replies", targetRootId] },
			(prev) => {
				if (!prev || prev.pages.length === 0) {
					return prev;
				}
				const alreadyExists = prev.pages.some((page) =>
					page.data.some((item) => item.id === createdReply.id),
				);
				if (alreadyExists) {
					return prev;
				}
				const lastIdx = prev.pages.length - 1;
				return {
					...prev,
					pages: prev.pages.map((page, index) =>
						index === lastIdx
							? { ...page, data: [...page.data, createdReply] }
							: page,
					),
				};
			},
		);

		syncPoemEngagementCaches(queryClient, poemId, {
			commentsCount: currentPoemCommentsCount + 1,
		});
		onReplyCreated?.(createdReply, targetRootId);
	}

	const replies = repliesQuery.data?.pages.flatMap((page) => page.data) ?? [];
	const createdLabel = formatPoemDate(comment.createdAt);

	return (
		<article className="rounded-xl border border-hairline bg-canvas p-4">
			<div className="flex flex-wrap items-start justify-between gap-2">
				{comment.isDeletedAuthor || !author ? (
					<div className="flex items-center gap-2.5">
						<span
							aria-hidden="true"
							className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-full border border-hairline bg-subtle text-xs font-semibold text-muted"
						>
							--
						</span>
						<div>
							<p className="text-sm font-semibold text-muted">Deleted Poet</p>
							{createdLabel && (
								<p className="text-xs text-muted">{createdLabel}</p>
							)}
						</div>
					</div>
				) : (
					<Link
						to={`/u/${author.username}`}
						className="inline-flex min-h-11 items-center gap-2.5 text-ink hover:text-accent"
					>
						<UserAvatar
							avatarUrl={author.avatarUrl}
							displayName={author.displayName}
							username={author.username}
							sizeClass="h-8 w-8"
							textClass="text-xs"
						/>
						<span className="min-w-0">
							<span className="bidi-plaintext block truncate text-sm font-semibold">
								{author.displayName}
							</span>
							<span className="block truncate text-xs text-muted">
								@{author.username}
								{createdLabel ? ` · ${createdLabel}` : ""}
								{isEdited ? " · (edited)" : ""}
							</span>
						</span>
					</Link>
				)}
			</div>

			{isReply && replyToUser && (
				<p className="mt-2 text-xs text-muted">
					Replying to{" "}
					<Link
						to={`/u/${replyToUser.username}`}
						className="font-medium text-accent hover:underline"
					>
						@{replyToUser.username}
					</Link>
				</p>
			)}

			{editing ? (
				<form
					onSubmit={(event) => void handleEditSubmit(event)}
					noValidate
					className="mt-3 space-y-3"
				>
					<div className="flex items-center justify-between gap-2">
						<label
							htmlFor={editInputId}
							className="text-xs font-medium text-muted"
						>
							Edit comment
						</label>
						<span className="text-xs tabular-nums text-muted">
							{editContent.length}/{MAX_COMMENT_LENGTH}
						</span>
					</div>
					<textarea
						id={editInputId}
						rows={3}
						maxLength={MAX_COMMENT_LENGTH}
						value={editContent}
						disabled={savingEdit}
						aria-invalid={Boolean(editError)}
						aria-describedby={editError ? editErrorId : undefined}
						onChange={(event) => setEditContent(event.target.value)}
						className={`${INPUT_CLASS} bidi-plaintext min-h-20 resize-y`}
					/>
					<FieldError id={editErrorId} message={editError ?? undefined} />
					<div className="flex flex-wrap gap-2">
						<button
							type="submit"
							disabled={savingEdit}
							className="inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-xs font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
						>
							{savingEdit ? "Saving..." : "Save"}
						</button>
						<button
							type="button"
							disabled={savingEdit}
							onClick={() => {
								setEditing(false);
								setEditContent(activeComment.content);
								setEditError(null);
							}}
							className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-4 py-2 text-xs font-medium text-ink transition-colors hover:border-accent disabled:opacity-60"
						>
							Cancel
						</button>
					</div>
				</form>
			) : (
				<p className="bidi-plaintext mt-2.5 whitespace-pre-wrap break-words text-sm leading-relaxed text-ink">
					{activeComment.content}
				</p>
			)}

			{!comment.isDeletedAuthor && !editing && (
				<div className="mt-3 flex flex-wrap items-center gap-2">
					<button
						type="button"
						aria-pressed={isLiked}
						aria-label={isLiked ? "Unlike comment" : "Like comment"}
						disabled={likeMutation.isPending}
						onClick={handleToggleLike}
						className={[
							"inline-flex min-h-11 items-center gap-1.5 rounded-lg border px-3 py-1.5 text-xs font-medium transition-colors disabled:opacity-75",
							isLiked
								? "border-accent bg-subtle text-accent"
								: "border-hairline bg-surface text-ink hover:border-accent",
						].join(" ")}
					>
						<span>{isLiked ? "Liked" : "Like"}</span>
						<span className="tabular-nums text-muted">{likesCount}</span>
					</button>

					<button
						type="button"
						aria-expanded={showReplyForm}
						onClick={handleOpenReply}
						className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-3 py-1.5 text-xs font-medium text-ink transition-colors hover:border-accent"
					>
						Reply
					</button>

					{canEdit && (
						<button
							type="button"
							onClick={() => {
								setEditError(null);
								setEditContent(activeComment.content);
								setEditing(true);
							}}
							className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-3 py-1.5 text-xs font-medium text-ink transition-colors hover:border-accent"
						>
							Edit
						</button>
					)}

					{canDelete && (
						<button
							type="button"
							onClick={() => {
								setActionError(null);
								setConfirmingDelete((prev) => !prev);
							}}
							className="inline-flex min-h-11 items-center rounded-lg border border-danger/30 bg-surface px-3 py-1.5 text-xs font-medium text-danger transition-colors hover:border-danger"
						>
							Delete
						</button>
					)}

					{canReport && (
						<button
							type="button"
							onClick={handleOpenReport}
							className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-3 py-1.5 text-xs font-medium text-muted transition-colors hover:border-accent hover:text-ink"
						>
							Report
						</button>
					)}
				</div>
			)}

			{confirmingDelete && (
				<div className="mt-3 flex flex-wrap items-center justify-between gap-2 rounded-lg border border-danger/30 bg-surface p-3">
					<p className="text-xs font-medium text-ink">
						{!isReply && comment.repliesCount > 0
							? "Delete your comment? Replies will remain visible under Deleted Poet."
							: "Delete this comment permanently?"}
					</p>
					<div className="flex flex-wrap gap-2">
						<button
							type="button"
							disabled={deleting}
							onClick={() => setConfirmingDelete(false)}
							className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-3 py-1.5 text-xs font-medium text-ink transition-colors hover:border-accent disabled:opacity-60"
						>
							Cancel
						</button>
						<button
							type="button"
							disabled={deleting}
							onClick={() => void handleDeleteConfirm()}
							className="inline-flex min-h-11 items-center rounded-lg bg-danger px-3 py-1.5 text-xs font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
						>
							{deleting ? "Deleting..." : "Confirm delete"}
						</button>
					</div>
				</div>
			)}

			{gateReason && (
				<div className="mt-3">
					<SocialGateNotice
						reason={gateReason}
						actionLabel={gateActionLabel}
						onDismiss={() => setGateReason(null)}
					/>
				</div>
			)}

			{actionError && (
				<div className="mt-3">
					<FormAlert variant="error">{actionError}</FormAlert>
				</div>
			)}

			{showReplyForm && author && (
				<form
					onSubmit={(event) => void handleReplySubmit(event)}
					noValidate
					className="mt-3 space-y-2 rounded-lg border border-hairline bg-surface p-3"
				>
					<div className="flex items-center justify-between gap-2">
						<label
							htmlFor={replyInputId}
							className="text-xs font-medium text-muted"
						>
							Replying to @{author.username}
						</label>
						<span className="text-xs tabular-nums text-muted">
							{replyContent.length}/{MAX_COMMENT_LENGTH}
						</span>
					</div>
					<textarea
						id={replyInputId}
						rows={2}
						maxLength={MAX_COMMENT_LENGTH}
						value={replyContent}
						disabled={submittingReply}
						aria-invalid={Boolean(replyError)}
						aria-describedby={replyError ? replyErrorId : undefined}
						onChange={(event) => setReplyContent(event.target.value)}
						placeholder={`Write a reply to @${author.username}...`}
						className={`${INPUT_CLASS} bidi-plaintext min-h-16 resize-y`}
					/>
					<FieldError id={replyErrorId} message={replyError ?? undefined} />
					<div className="flex flex-wrap gap-2">
						<button
							type="submit"
							disabled={submittingReply}
							className="inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-xs font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
						>
							{submittingReply ? "Posting..." : "Post reply"}
						</button>
						<button
							type="button"
							disabled={submittingReply}
							onClick={() => {
								setShowReplyForm(false);
								setReplyError(null);
							}}
							className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-xs font-medium text-ink transition-colors hover:border-accent disabled:opacity-60"
						>
							Cancel
						</button>
					</div>
				</form>
			)}

			{!isReply && comment.repliesCount > 0 && (
				<div className="mt-3 border-t border-hairline pt-2">
					<button
						type="button"
						aria-expanded={repliesExpanded}
						onClick={() => setRepliesExpanded((prev) => !prev)}
						className="inline-flex min-h-11 items-center text-xs font-medium text-accent hover:underline"
					>
						{repliesExpanded
							? "Hide replies"
							: `View ${comment.repliesCount} ${comment.repliesCount === 1 ? "reply" : "replies"}`}
					</button>

					{repliesExpanded && (
						<div className="mt-2 space-y-3 border-l-2 border-hairline pl-4">
							{repliesQuery.isPending ? (
								<div
									aria-busy="true"
									aria-label="Loading replies"
									className="space-y-2"
								>
									<div className="h-16 animate-pulse rounded-lg border border-hairline bg-subtle" />
								</div>
							) : repliesQuery.isError ? (
								<div
									role="alert"
									className="rounded-lg border border-danger/30 bg-surface p-3"
								>
									<p className="text-xs font-semibold text-danger">
										Could not load replies
									</p>
									<p className="mt-1 text-xs text-muted">
										{extractApiErrorMessage(
											repliesQuery.error,
											"Unable to load replies right now.",
										)}
									</p>
									<button
										type="button"
										onClick={() => void repliesQuery.refetch()}
										disabled={repliesQuery.isFetching}
										className="mt-2 inline-flex min-h-11 items-center rounded-lg bg-accent px-3 py-1.5 text-xs font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
									>
										{repliesQuery.isFetching ? "Retrying..." : "Retry"}
									</button>
								</div>
							) : replies.length === 0 ? (
								<p className="text-xs text-muted">No replies yet.</p>
							) : (
								<>
									<ul className="space-y-2.5">
										{replies.map((reply) => (
											<li key={reply.id}>
												<CommentItem
													comment={reply}
													poemId={poemId}
													poemAuthorId={poemAuthorId}
													currentPoemCommentsCount={currentPoemCommentsCount}
													rootParentId={comment.id}
													onReplyCreated={handleNestedReplyCreated}
												/>
											</li>
										))}
									</ul>

									{repliesQuery.hasNextPage && (
										<button
											type="button"
											onClick={() => void repliesQuery.fetchNextPage()}
											disabled={repliesQuery.isFetchingNextPage}
											className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-3.5 py-2 text-xs font-medium text-ink transition-colors hover:border-accent disabled:opacity-60"
										>
											{repliesQuery.isFetchingNextPage
												? "Loading more replies..."
												: "Load more replies"}
										</button>
									)}
								</>
							)}
						</div>
					)}
				</div>
			)}

			{showReportModal && author && (
				<ReportModal
					targetType="comment"
					targetId={comment.id}
					targetLabel={`@${author.username}'s comment`}
					onClose={() => setShowReportModal(false)}
				/>
			)}
		</article>
	);
}
