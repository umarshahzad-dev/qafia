import {
	type Comment,
	extractApiErrorDetail,
	extractApiErrorMessage,
} from "@qafia/api-client";
import {
	type InfiniteData,
	useInfiniteQuery,
	useQueryClient,
} from "@tanstack/react-query";
import { type FormEvent, useId, useState } from "react";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import { FieldError, INPUT_CLASS } from "../auth/AuthPrimitives";
import {
	CommentItem,
	type CommentListPageData,
	MAX_COMMENT_LENGTH,
} from "./CommentItem";
import {
	SocialGateNotice,
	checkVerifiedActionGate,
	syncPoemEngagementCaches,
} from "./socialUtils";

export interface CommentsSectionProps {
	poemId: string;
	poemAuthorId: string;
	commentsCount: number;
}

export function CommentsSection({
	poemId,
	poemAuthorId,
	commentsCount,
}: CommentsSectionProps) {
	const apiClient = useApiClient();
	const { status, user } = useAuth();
	const queryClient = useQueryClient();

	const composerId = useId();
	const composerErrId = useId();

	const [content, setContent] = useState("");
	const [submitting, setSubmitting] = useState(false);
	const [composerError, setComposerError] = useState<string | null>(null);

	const queryKey = ["comments", poemId, user?.id ?? "guest"] as const;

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
	} = useInfiniteQuery<CommentListPageData, unknown>({
		queryKey,
		enabled: poemId.trim().length > 0,
		initialPageParam: undefined as string | undefined,
		queryFn: async ({ pageParam }) => {
			const cursor = typeof pageParam === "string" ? pageParam : undefined;
			const result = await apiClient.GET("/api/v1/poems/{poemId}/comments", {
				params: {
					path: { poemId },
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
					`Unable to load comments (HTTP ${result.response.status}).`,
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

	const gate = checkVerifiedActionGate(status, user, false);

	async function handleSubmit(event: FormEvent<HTMLFormElement>) {
		event.preventDefault();
		if (submitting || gate) {
			return;
		}
		const trimmed = content.trim();
		if (!trimmed) {
			setComposerError("Enter a comment before posting.");
			return;
		}
		if (trimmed.length > MAX_COMMENT_LENGTH) {
			setComposerError(
				`Comment must be ${MAX_COMMENT_LENGTH} characters or fewer.`,
			);
			return;
		}

		setSubmitting(true);
		setComposerError(null);
		try {
			const result = await apiClient.POST("/api/v1/poems/{poemId}/comments", {
				params: { path: { poemId } },
				body: { content: trimmed },
			});
			if (result.error !== undefined) {
				const detail = extractApiErrorDetail(
					result.error,
					"Unable to post comment.",
				);
				setComposerError(detail.fields?.content?.[0] ?? detail.message);
				return;
			}
			if (result.response && !result.response.ok) {
				setComposerError(
					`Unable to post comment (HTTP ${result.response.status}).`,
				);
				return;
			}
			if (!result.data?.data) {
				setComposerError("Comment payload missing.");
				return;
			}
			const created = result.data.data;
			setContent("");

			queryClient.setQueryData<InfiniteData<CommentListPageData>>(
				queryKey,
				(prev) => {
					if (!prev || prev.pages.length === 0) {
						return {
							pageParams: [undefined],
							pages: [{ data: [created], pagination: { hasMore: false } }],
						};
					}
					const lastIdx = prev.pages.length - 1;
					return {
						...prev,
						pages: prev.pages.map((page, index) =>
							index === lastIdx
								? { ...page, data: [...page.data, created] }
								: page,
						),
					};
				},
			);

			syncPoemEngagementCaches(queryClient, poemId, {
				commentsCount: commentsCount + 1,
			});
		} catch (err) {
			setComposerError(extractApiErrorMessage(err, "Unable to post comment."));
		} finally {
			setSubmitting(false);
		}
	}

	function handleTopLevelReplyCreated(
		createdReply: Comment,
		rootParentId: string,
	) {
		queryClient.setQueryData<InfiniteData<CommentListPageData>>(
			queryKey,
			(prev) => {
				if (!prev) {
					return prev;
				}
				return {
					...prev,
					pages: prev.pages.map((page) => ({
						...page,
						data: page.data.map((item) =>
							item.id === rootParentId
								? { ...item, repliesCount: item.repliesCount + 1 }
								: item,
						),
					})),
				};
			},
		);

		queryClient.setQueriesData<InfiniteData<CommentListPageData>>(
			{ queryKey: ["comment-replies", rootParentId] },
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
			commentsCount: commentsCount + 1,
		});
	}

	const comments = data?.pages.flatMap((page) => page.data) ?? [];

	return (
		<section
			id="comments"
			aria-labelledby="comments-heading"
			className="rounded-xl border border-hairline bg-surface p-6 sm:p-8"
		>
			<div className="flex flex-wrap items-baseline justify-between gap-2 border-b border-hairline pb-4">
				<h2
					id="comments-heading"
					className="font-display text-xl font-semibold text-ink"
				>
					Responses
				</h2>
				<span className="text-xs tabular-nums text-muted">
					{commentsCount} {commentsCount === 1 ? "comment" : "comments"}
				</span>
			</div>

			<div className="mt-5">
				{gate ? (
					<SocialGateNotice
						reason={gate}
						actionLabel="share a response on this poem"
					/>
				) : (
					<form
						onSubmit={(event) => void handleSubmit(event)}
						noValidate
						className="space-y-3"
					>
						<div className="flex items-center justify-between gap-2">
							<label
								htmlFor={composerId}
								className="text-sm font-medium text-ink"
							>
								Add a response
							</label>
							<span className="text-xs tabular-nums text-muted">
								{content.length}/{MAX_COMMENT_LENGTH}
							</span>
						</div>
						<textarea
							id={composerId}
							rows={3}
							maxLength={MAX_COMMENT_LENGTH}
							value={content}
							disabled={submitting}
							aria-invalid={Boolean(composerError)}
							aria-describedby={composerError ? composerErrId : undefined}
							onChange={(event) => setContent(event.target.value)}
							placeholder="Share your thoughts on this poem..."
							className={`${INPUT_CLASS} bidi-plaintext min-h-24 resize-y`}
						/>
						<FieldError
							id={composerErrId}
							message={composerError ?? undefined}
						/>
						<div className="flex justify-end">
							<button
								type="submit"
								disabled={submitting}
								className="inline-flex min-h-11 items-center rounded-lg bg-accent px-5 py-2.5 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
							>
								{submitting ? "Posting..." : "Post comment"}
							</button>
						</div>
					</form>
				)}
			</div>

			<div className="mt-6">
				{isPending ? (
					<div
						aria-busy="true"
						aria-label="Loading comments"
						className="space-y-3"
					>
						<div className="h-24 animate-pulse rounded-xl border border-hairline bg-subtle" />
						<div className="h-24 animate-pulse rounded-xl border border-hairline bg-subtle" />
					</div>
				) : isError ? (
					<div
						role="alert"
						className="rounded-xl border border-danger/30 bg-canvas p-5"
					>
						<p className="text-sm font-semibold text-danger">
							Could not load comments
						</p>
						<p className="mt-1 text-xs text-muted">
							{extractApiErrorMessage(
								error,
								"Unable to load comments right now. Please try again.",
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
				) : comments.length === 0 ? (
					<div className="rounded-xl border border-hairline bg-canvas p-6 text-center">
						<p className="text-sm font-medium text-ink">
							No comments yet — share the first response.
						</p>
					</div>
				) : (
					<div className="space-y-4">
						<ul className="space-y-3">
							{comments.map((comment) => (
								<li key={comment.id}>
									<CommentItem
										comment={comment}
										poemId={poemId}
										poemAuthorId={poemAuthorId}
										currentPoemCommentsCount={commentsCount}
										onReplyCreated={handleTopLevelReplyCreated}
									/>
								</li>
							))}
						</ul>

						{hasNextPage && (
							<div className="pt-2">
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
		</section>
	);
}
