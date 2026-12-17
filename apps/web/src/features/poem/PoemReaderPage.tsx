import {
	type Poem,
	extractApiErrorDetail,
	extractApiErrorMessage,
} from "@qafia/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useId, useState } from "react";
import { Link, useLocation, useNavigate, useParams } from "react-router";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import {
	DEFAULT_LANGUAGE_NAMES,
	formatPoemDate,
	poemDirection,
	poemFontClass,
	poemTitleFontClass,
	splitPoemStanzas,
	withStableKeys,
} from "../../shared/poetry";
import { FormAlert } from "../auth/AuthPrimitives";
import { clearDraftBackup } from "../editor/draftStorage";
import { UserAvatar } from "../profile/UserAvatar";
import { CommentsSection } from "../social/CommentsSection";
import { FollowButton } from "../social/FollowButton";
import { PoemEngagementBar } from "../social/PoemEngagementBar";
import { ReportModal } from "../social/ReportModal";
import {
	SocialGateNotice,
	type SocialGateReason,
	checkVerifiedActionGate,
} from "../social/socialUtils";
import { AIAnalysisPanel } from "./AIAnalysisPanel";
import { ProsodyPanel } from "./ProsodyPanel";
import { ShareCardModal } from "./ShareCardModal";

class PoemNotFoundError extends Error {
	constructor() {
		super("Poem not found.");
		this.name = "PoemNotFoundError";
	}
}

function DeletePoemModal({
	poemTitle,
	deleting,
	error,
	onConfirm,
	onClose,
}: {
	poemTitle: string;
	deleting: boolean;
	error: string | null;
	onConfirm: () => void;
	onClose: () => void;
}) {
	const titleId = useId();

	useEffect(() => {
		function handleKeyDown(event: KeyboardEvent) {
			if (event.key === "Escape") {
				onClose();
			}
		}
		window.addEventListener("keydown", handleKeyDown);
		return () => window.removeEventListener("keydown", handleKeyDown);
	}, [onClose]);

	return (
		<div className="fixed inset-0 z-50 flex items-center justify-center bg-ink/50 p-4">
			<dialog
				open
				aria-modal="true"
				aria-labelledby={titleId}
				className="static m-0 w-full max-w-md rounded-xl border border-hairline bg-surface p-6 text-ink shadow-lg"
			>
				<h2
					id={titleId}
					className="font-display text-xl font-semibold text-ink"
				>
					Delete poem
				</h2>
				<p className="mt-2 text-sm text-muted">
					Permanently delete{" "}
					<span className="bidi-plaintext font-medium text-ink">
						{poemTitle}
					</span>
					? This removes it from your profile and any chapbooks.
				</p>

				{error && (
					<div className="mt-4">
						<FormAlert variant="error">{error}</FormAlert>
					</div>
				)}

				<div className="mt-6 flex flex-wrap justify-end gap-2">
					<button
						type="button"
						disabled={deleting}
						onClick={onClose}
						className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-sm font-medium text-ink transition-colors hover:border-accent disabled:opacity-60"
					>
						Cancel
					</button>
					<button
						type="button"
						disabled={deleting}
						onClick={onConfirm}
						className="inline-flex min-h-11 items-center rounded-lg bg-danger px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
					>
						{deleting ? "Deleting..." : "Delete permanently"}
					</button>
				</div>
			</dialog>
		</div>
	);
}

export function PoemReaderPage() {
	const { poemId = "" } = useParams<{ poemId: string }>();
	const trimmedPoemId = poemId.trim();
	const apiClient = useApiClient();
	const { status, user, refreshUser } = useAuth();
	const navigate = useNavigate();
	const location = useLocation();
	const queryClient = useQueryClient();

	const initialAddedLang =
		typeof location.state === "object" &&
		location.state !== null &&
		"addedLanguage" in location.state &&
		typeof (location.state as { addedLanguage?: unknown }).addedLanguage ===
			"string"
			? (location.state as { addedLanguage: string }).addedLanguage
			: undefined;

	const [showShareModal, setShowShareModal] = useState(false);
	const [showDeleteModal, setShowDeleteModal] = useState(false);
	const [showReportModal, setShowReportModal] = useState(false);
	const [reportGate, setReportGate] = useState<SocialGateReason | null>(null);
	const [mutating, setMutating] = useState<
		"publish" | "unpublish" | "archive" | "delete" | null
	>(null);
	const [actionError, setActionError] = useState<string | null>(null);
	const [actionNotice, setActionNotice] = useState<string | null>(() => {
		if (!initialAddedLang) {
			return null;
		}
		const langName =
			DEFAULT_LANGUAGE_NAMES[initialAddedLang] ??
			initialAddedLang.toUpperCase();
		return `Poem published. ${langName} was added to your profile languages.`;
	});

	const {
		data: poem,
		error,
		isPending,
		isError,
		isFetching,
		refetch,
	} = useQuery<Poem, unknown>({
		queryKey: ["poem", trimmedPoemId, user?.id ?? "guest"],
		enabled: trimmedPoemId.length > 0,
		queryFn: async () => {
			const result = await apiClient.GET("/api/v1/poems/{poemId}", {
				params: { path: { poemId: trimmedPoemId } },
			});
			if (result.response?.status === 404) {
				throw new PoemNotFoundError();
			}
			if (result.error !== undefined) {
				const detail = extractApiErrorDetail(result.error);
				if (detail.code === "NOT_FOUND") {
					throw new PoemNotFoundError();
				}
				throw result.error;
			}
			if (result.response && !result.response.ok) {
				throw new Error(
					`Unable to load poem (HTTP ${result.response.status}).`,
				);
			}
			if (!result.data?.data) {
				throw new Error("Poem payload missing.");
			}
			return result.data.data;
		},
	});

	if (!trimmedPoemId) {
		return (
			<section className="rounded-xl border border-hairline bg-surface p-6 sm:p-8">
				<h1 className="font-display text-2xl font-semibold text-ink">
					Poem not found
				</h1>
				<p className="mt-2 text-sm text-muted">
					No poem identifier was provided in this address.
				</p>
				<Link
					to="/"
					className="mt-4 inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90"
				>
					Back to Home
				</Link>
			</section>
		);
	}

	if (isPending) {
		return (
			<section aria-busy="true" aria-label="Loading poem" className="space-y-5">
				<div className="rounded-xl border border-hairline bg-surface p-6 sm:p-8">
					<div className="flex items-center gap-3">
						<div className="h-10 w-10 animate-pulse rounded-full bg-subtle" />
						<div className="space-y-1.5">
							<div className="h-4 w-32 animate-pulse rounded bg-subtle" />
							<div className="h-3 w-24 animate-pulse rounded bg-subtle" />
						</div>
					</div>
					<div className="mt-6 h-8 w-3/5 animate-pulse rounded bg-subtle" />
					<div className="mt-5 space-y-2.5">
						<div className="h-4 w-full animate-pulse rounded bg-subtle" />
						<div className="h-4 w-5/6 animate-pulse rounded bg-subtle" />
						<div className="h-4 w-4/5 animate-pulse rounded bg-subtle" />
					</div>
				</div>
				<div className="h-36 animate-pulse rounded-xl border border-hairline bg-surface" />
			</section>
		);
	}

	if (isError) {
		if (error instanceof PoemNotFoundError) {
			return (
				<section className="rounded-xl border border-hairline bg-surface p-6 sm:p-8">
					<p className="text-xs font-semibold uppercase tracking-widest text-accent">
						404
					</p>
					<h1 className="mt-2 font-display text-2xl font-semibold text-ink">
						Poem not found
					</h1>
					<p className="mt-2 text-sm text-muted">
						This poem does not exist, is private, or is no longer available.
					</p>
					<Link
						to="/"
						className="mt-5 inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90"
					>
						Back to Home
					</Link>
				</section>
			);
		}

		return (
			<section
				role="alert"
				className="rounded-xl border border-danger/30 bg-surface p-6"
			>
				<h1 className="text-base font-semibold text-danger">
					Could not load poem
				</h1>
				<p className="mt-1.5 text-sm text-muted">
					{extractApiErrorMessage(
						error,
						"Unable to load this poem right now. Please try again.",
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
		);
	}

	if (!poem) {
		return null;
	}

	const isOwner = status === "authenticated" && user?.id === poem.author.id;
	const isVerified = Boolean(user?.emailVerified);
	const dir = poemDirection(poem.language);
	const fontClass = poemFontClass(poem.language);
	const stanzas = withStableKeys(splitPoemStanzas(poem.content));
	const secondaryLanguages = poem.secondaryLanguages ?? [];
	const hashtags = poem.hashtags ?? [];
	const dateLabel = formatPoemDate(poem.publishedAt ?? poem.createdAt);

	async function invalidatePoemCaches(authorUsername: string) {
		await Promise.all([
			queryClient.invalidateQueries({ queryKey: ["poem", trimmedPoemId] }),
			queryClient.invalidateQueries({ queryKey: ["my-poems"] }),
			queryClient.invalidateQueries({
				queryKey: ["user-poems", authorUsername.toLowerCase()],
			}),
			queryClient.invalidateQueries({
				queryKey: ["profile", authorUsername.toLowerCase()],
			}),
		]);
	}

	async function handleLifecycle(action: "publish" | "unpublish" | "archive") {
		if (!poem || mutating) {
			return;
		}
		if (action === "publish" && !isVerified) {
			setActionError("Verify your email address before publishing poems.");
			return;
		}
		setMutating(action);
		setActionError(null);
		setActionNotice(null);
		try {
			const path =
				action === "publish"
					? "/api/v1/poems/{poemId}/publish"
					: action === "unpublish"
						? "/api/v1/poems/{poemId}/unpublish"
						: "/api/v1/poems/{poemId}/archive";
			const result = await apiClient.POST(path, {
				params: { path: { poemId: poem.id } },
			});
			if (result.error !== undefined) {
				setActionError(
					extractApiErrorMessage(result.error, `Unable to ${action} poem.`),
				);
				return;
			}
			if (result.response && !result.response.ok) {
				setActionError(
					`Unable to ${action} poem (HTTP ${result.response.status}).`,
				);
				return;
			}
			if (action === "publish") {
				const addedLang =
					"meta" in (result.data ?? {})
						? (result.data as { meta?: { addedLanguage?: string } }).meta
								?.addedLanguage
						: undefined;
				if (addedLang) {
					await refreshUser();
					const langName =
						DEFAULT_LANGUAGE_NAMES[addedLang] ?? addedLang.toUpperCase();
					setActionNotice(
						`Poem published. ${langName} was added to your profile languages.`,
					);
				} else {
					setActionNotice("Poem published.");
				}
			} else if (action === "unpublish") {
				setActionNotice("Poem moved back to drafts.");
			} else {
				setActionNotice("Poem archived.");
			}
			await invalidatePoemCaches(poem.author.username);
		} catch (err) {
			setActionError(extractApiErrorMessage(err, `Unable to ${action} poem.`));
		} finally {
			setMutating(null);
		}
	}

	async function handleDeleteConfirm() {
		if (!poem || mutating) {
			return;
		}
		setMutating("delete");
		setActionError(null);
		try {
			const result = await apiClient.DELETE("/api/v1/poems/{poemId}", {
				params: { path: { poemId: poem.id } },
			});
			if (result.error !== undefined) {
				setActionError(
					extractApiErrorMessage(result.error, "Unable to delete poem."),
				);
				return;
			}
			if (result.response && !result.response.ok) {
				setActionError(
					`Unable to delete poem (HTTP ${result.response.status}).`,
				);
				return;
			}
			clearDraftBackup(user?.id, poem.id);
			await invalidatePoemCaches(poem.author.username);
			setShowDeleteModal(false);
			navigate(`/u/${poem.author.username}`);
		} catch (err) {
			setActionError(extractApiErrorMessage(err, "Unable to delete poem."));
		} finally {
			setMutating(null);
		}
	}

	return (
		<div className="space-y-6">
			{actionError && <FormAlert variant="error">{actionError}</FormAlert>}
			{actionNotice && <FormAlert variant="success">{actionNotice}</FormAlert>}

			<article className="rounded-xl border border-hairline bg-surface p-6 sm:p-8">
				<div className="flex flex-wrap items-start justify-between gap-4 border-b border-hairline pb-5">
					<Link
						to={`/u/${poem.author.username}`}
						className="inline-flex min-h-11 items-center gap-3 text-ink hover:text-accent"
					>
						<UserAvatar
							avatarUrl={poem.author.avatarUrl}
							displayName={poem.author.displayName}
							username={poem.author.username}
							sizeClass="h-10 w-10"
							textClass="text-xs"
						/>
						<span className="min-w-0">
							<span className="block truncate text-sm font-semibold">
								{poem.author.displayName}
							</span>
							<span className="block truncate text-xs text-muted">
								@{poem.author.username}
								{dateLabel ? ` · ${dateLabel}` : ""}
							</span>
						</span>
					</Link>

					<div className="flex flex-wrap items-center gap-2">
						{!isOwner && (
							<FollowButton
								userId={poem.author.id}
								username={poem.author.username}
								isFollowing={poem.author.isFollowing}
								compact
							/>
						)}
						{poem.status !== "published" && (
							<span className="rounded-full border border-warning/40 bg-subtle px-2.5 py-0.5 text-xs font-medium capitalize text-warning">
								{poem.status}
							</span>
						)}
						<span className="rounded-full border border-accent/30 bg-subtle px-2.5 py-0.5 text-xs font-medium uppercase text-accent">
							{poem.language}
						</span>
						{secondaryLanguages.map((code) => (
							<span
								key={code}
								className="rounded-full border border-hairline bg-canvas px-2.5 py-0.5 text-xs uppercase text-muted"
							>
								{code}
							</span>
						))}
					</div>
				</div>

				<h1
					lang={poem.language}
					dir={dir}
					className={`bidi-plaintext ${poemTitleFontClass(poem.language)} mt-6 text-2xl font-semibold tracking-tight text-ink sm:text-3xl`}
				>
					{poem.title}
				</h1>

				<div
					lang={poem.language}
					dir={dir}
					className={`bidi-plaintext ${fontClass} mt-6 max-w-[65ch] space-y-5 text-base text-ink sm:text-lg`}
				>
					{stanzas.length > 0 ? (
						stanzas.map((stanza) => (
							<p key={stanza.key} className="whitespace-pre-wrap break-words">
								{stanza.value}
							</p>
						))
					) : (
						<p className="whitespace-pre-wrap break-words">{poem.content}</p>
					)}
				</div>

				{hashtags.length > 0 && (
					<ul className="mt-6 flex flex-wrap gap-2 border-t border-hairline pt-4">
						{hashtags.map((tag) => (
							<li
								key={tag}
								className="bidi-plaintext rounded-full border border-hairline bg-subtle px-3 py-1 text-xs text-muted"
							>
								#{tag}
							</li>
						))}
					</ul>
				)}

				<div className="mt-6 space-y-3 border-t border-hairline pt-4">
					<div className="flex flex-wrap items-center justify-between gap-3">
						<div className="flex flex-wrap items-center gap-2">
							{poem.status === "published" && (
								<>
									<PoemEngagementBar poem={poem} />
									<button
										type="button"
										onClick={() => setShowShareModal(true)}
										className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-sm font-medium text-ink transition-colors hover:border-accent hover:text-accent"
									>
										Share Card
									</button>
									{!isOwner && (
										<button
											type="button"
											onClick={() => {
												const gate = checkVerifiedActionGate(
													status,
													user,
													false,
												);
												if (gate) {
													setReportGate(gate);
													return;
												}
												setReportGate(null);
												setShowReportModal(true);
											}}
											className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-3.5 py-2 text-sm font-medium text-muted transition-colors hover:border-accent hover:text-ink"
										>
											Report
										</button>
									)}
								</>
							)}
						</div>

						{isOwner && (
							<div className="flex flex-wrap items-center gap-2">
								<Link
									to={`/write/${poem.id}`}
									className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-sm font-medium text-ink transition-colors hover:border-accent"
								>
									Edit
								</Link>

								{poem.status !== "published" ? (
									<button
										type="button"
										disabled={!isVerified || mutating !== null}
										onClick={() => void handleLifecycle("publish")}
										className="inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-50"
									>
										{mutating === "publish" ? "Publishing..." : "Publish"}
									</button>
								) : (
									<>
										<button
											type="button"
											disabled={mutating !== null}
											onClick={() => void handleLifecycle("unpublish")}
											className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-3.5 py-2 text-sm font-medium text-ink transition-colors hover:border-accent disabled:opacity-50"
										>
											{mutating === "unpublish" ? "Updating..." : "Unpublish"}
										</button>
										<button
											type="button"
											disabled={mutating !== null}
											onClick={() => void handleLifecycle("archive")}
											className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-3.5 py-2 text-sm font-medium text-ink transition-colors hover:border-accent disabled:opacity-50"
										>
											{mutating === "archive" ? "Archiving..." : "Archive"}
										</button>
									</>
								)}

								<button
									type="button"
									disabled={mutating !== null}
									onClick={() => {
										setActionError(null);
										setShowDeleteModal(true);
									}}
									className="inline-flex min-h-11 items-center rounded-lg border border-danger/30 bg-surface px-3.5 py-2 text-sm font-medium text-danger transition-colors hover:border-danger disabled:opacity-50"
								>
									Delete
								</button>
							</div>
						)}
					</div>

					{reportGate && (
						<SocialGateNotice
							reason={reportGate}
							actionLabel="report this poem"
							onDismiss={() => setReportGate(null)}
						/>
					)}
				</div>

				{isOwner && poem.status !== "published" && !isVerified && (
					<div className="mt-4">
						<FormAlert variant="warning">
							Verify your email address before publishing this poem.
						</FormAlert>
					</div>
				)}
			</article>

			<ProsodyPanel prosody={poem.prosodyResult} />

			<AIAnalysisPanel poem={poem} />

			{poem.status === "published" && (
				<CommentsSection
					poemId={poem.id}
					poemAuthorId={poem.author.id}
					commentsCount={poem.commentsCount}
				/>
			)}

			{showShareModal && poem.status === "published" && (
				<ShareCardModal poem={poem} onClose={() => setShowShareModal(false)} />
			)}

			{!isOwner && showReportModal && (
				<ReportModal
					targetType="poem"
					targetId={poem.id}
					targetLabel={poem.title}
					onClose={() => setShowReportModal(false)}
				/>
			)}

			{isOwner && showDeleteModal && (
				<DeletePoemModal
					poemTitle={poem.title}
					deleting={mutating === "delete"}
					error={actionError}
					onConfirm={() => void handleDeleteConfirm()}
					onClose={() => setShowDeleteModal(false)}
				/>
			)}
		</div>
	);
}
