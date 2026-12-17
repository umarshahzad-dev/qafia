import {
	type CollectionDetail,
	type Pagination,
	type Poem,
	extractApiErrorDetail,
	extractApiErrorMessage,
} from "@qafia/api-client";
import { useInfiniteQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo, useState } from "react";
import { Link, useNavigate, useParams } from "react-router";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import {
	poemDirection,
	poemFontClass,
	poemTitleFontClass,
} from "../../shared/poetry";
import { FormAlert } from "../auth/AuthPrimitives";
import { ShareCardModal } from "../poem/ShareCardModal";
import { UserAvatar } from "../profile/UserAvatar";
import { PoemEngagementBar } from "../social/PoemEngagementBar";
import {
	AddPoemModal,
	DeleteCollectionModal,
	EditCollectionModal,
} from "./CollectionModals";

interface CollectionPageData {
	data: CollectionDetail;
	pagination: Pagination;
}

class CollectionNotFoundError extends Error {
	constructor() {
		super("Chapbook not found.");
		this.name = "CollectionNotFoundError";
	}
}

const MAX_EXCERPT_LINES = 6;
const MAX_EXCERPT_CHARS = 420;

function getExcerptInfo(content: string): {
	isLong: boolean;
	excerpt: string;
} {
	const lines = content.split("\n");
	if (lines.length > MAX_EXCERPT_LINES) {
		return {
			isLong: true,
			excerpt: `${lines.slice(0, MAX_EXCERPT_LINES).join("\n")}\n…`,
		};
	}
	if (content.length > MAX_EXCERPT_CHARS) {
		return {
			isLong: true,
			excerpt: `${content.slice(0, MAX_EXCERPT_CHARS).trimEnd()}…`,
		};
	}
	return { isLong: false, excerpt: content };
}

function CollectionPoemCard({
	poem,
	isOwner,
	removing,
	onRemove,
	onShare,
}: {
	poem: Poem;
	isOwner: boolean;
	removing: boolean;
	onRemove: (poemId: string) => void;
	onShare: (poem: Poem) => void;
}) {
	const [expanded, setExpanded] = useState(false);
	const dir = poemDirection(poem.language);
	const fontClass = poemFontClass(poem.language);
	const { isLong, excerpt } = useMemo(
		() => getExcerptInfo(poem.content),
		[poem.content],
	);
	const displayedText = isLong && !expanded ? excerpt : poem.content;

	const hashtags = poem.hashtags ?? [];
	return (
		<article className="rounded-xl border border-hairline bg-surface p-5 sm:p-6">
			<div className="flex flex-wrap items-start justify-between gap-3">
				<div className="flex min-w-0 items-center gap-3">
					<Link
						to={`/u/${poem.author.username}`}
						className="inline-flex min-h-11 items-center gap-2.5 text-sm text-ink hover:text-accent"
					>
						<UserAvatar
							avatarUrl={poem.author.avatarUrl}
							displayName={poem.author.displayName}
							username={poem.author.username}
							sizeClass="h-9 w-9"
							textClass="text-xs"
						/>
						<span className="min-w-0">
							<span className="block truncate font-medium">
								{poem.author.displayName}
							</span>
							<span className="block truncate text-xs text-muted">
								@{poem.author.username}
							</span>
						</span>
					</Link>
				</div>

				<div className="flex items-center gap-2">
					<span className="rounded-full border border-hairline bg-subtle px-2.5 py-1 text-xs font-medium uppercase text-muted">
						{poem.language}
					</span>
					{poem.status === "published" && (
						<button
							type="button"
							onClick={() => onShare(poem)}
							className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-3 py-1.5 text-xs font-medium text-ink transition-colors hover:border-accent"
						>
							Share Card
						</button>
					)}
					{isOwner && (
						<button
							type="button"
							disabled={removing}
							onClick={() => onRemove(poem.id)}
							className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-3 py-1.5 text-xs font-medium text-ink transition-colors hover:border-danger hover:text-danger disabled:opacity-50"
						>
							{removing ? "Removing..." : "Remove"}
						</button>
					)}
				</div>
			</div>

			<h2
				lang={poem.language}
				dir={dir}
				className={`bidi-plaintext ${poemTitleFontClass(poem.language)} mt-4 text-xl font-semibold text-ink`}
			>
				<Link
					to={`/p/${poem.id}`}
					className="transition-colors hover:text-accent"
				>
					{poem.title}
				</Link>
			</h2>

			<div
				lang={poem.language}
				dir={dir}
				className={`bidi-plaintext ${fontClass} mt-3 max-w-[65ch] whitespace-pre-wrap break-words text-base text-ink`}
			>
				{displayedText}
			</div>

			{isLong && (
				<div className="mt-3">
					<button
						type="button"
						aria-expanded={expanded}
						onClick={() => setExpanded((prev) => !prev)}
						className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-3.5 py-2 text-xs font-medium text-accent transition-colors hover:border-accent"
					>
						{expanded ? "Show less" : "Read full poem"}
					</button>
				</div>
			)}

			{hashtags.length > 0 && (
				<ul className="mt-4 flex flex-wrap gap-2">
					{hashtags.map((tag) => (
						<li
							key={tag}
							className="bidi-plaintext rounded-full border border-hairline bg-subtle px-2.5 py-0.5 text-xs text-muted"
						>
							#{tag}
						</li>
					))}
				</ul>
			)}

			{poem.status === "published" && (
				<div className="mt-4 border-t border-hairline pt-3">
					<PoemEngagementBar poem={poem} compact />
				</div>
			)}
		</article>
	);
}

export function CollectionPage() {
	const { collectionId = "" } = useParams<{ collectionId: string }>();
	const apiClient = useApiClient();
	const { status, user } = useAuth();
	const navigate = useNavigate();
	const queryClient = useQueryClient();

	const [showAddModal, setShowAddModal] = useState(false);
	const [showEditModal, setShowEditModal] = useState(false);
	const [showDeleteModal, setShowDeleteModal] = useState(false);
	const [sharePoem, setSharePoem] = useState<Poem | null>(null);
	const [removingPoemId, setRemovingPoemId] = useState<string | null>(null);
	const [removeError, setRemoveError] = useState<string | null>(null);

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
	} = useInfiniteQuery<CollectionPageData, unknown>({
		queryKey: ["collection", collectionId, user?.id ?? "guest"],
		enabled: collectionId.trim().length > 0,
		initialPageParam: undefined as string | undefined,
		queryFn: async ({ pageParam }) => {
			const cursor = typeof pageParam === "string" ? pageParam : undefined;
			const result = await apiClient.GET("/api/v1/collections/{collectionId}", {
				params: {
					path: { collectionId },
					query: {
						limit: 20,
						...(cursor ? { cursor } : {}),
					},
				},
			});
			if (result.response?.status === 404) {
				throw new CollectionNotFoundError();
			}
			if (result.error !== undefined) {
				const detail = extractApiErrorDetail(result.error);
				if (detail.code === "NOT_FOUND") {
					throw new CollectionNotFoundError();
				}
				throw result.error;
			}
			if (result.response && !result.response.ok) {
				throw new Error(
					`Unable to load chapbook (HTTP ${result.response.status}).`,
				);
			}
			if (!result.data?.data) {
				throw new Error("Collection payload missing.");
			}
			return {
				data: result.data.data,
				pagination: result.data.pagination ?? { hasMore: false },
			};
		},
		getNextPageParam: (lastPage) =>
			lastPage.pagination.hasMore ? lastPage.pagination.nextCursor : undefined,
	});

	if (!collectionId.trim()) {
		return (
			<section className="rounded-xl border border-hairline bg-surface p-6 sm:p-8">
				<h1 className="font-display text-2xl font-semibold text-ink">
					Chapbook not found
				</h1>
				<p className="mt-2 text-sm text-muted">
					No chapbook identifier was provided in this address.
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
			<section
				aria-busy="true"
				aria-label="Loading chapbook"
				className="space-y-4"
			>
				<div className="rounded-xl border border-hairline bg-surface p-6">
					<div className="h-7 w-56 animate-pulse rounded bg-subtle" />
					<div className="mt-3 h-4 w-40 animate-pulse rounded bg-subtle" />
					<div className="mt-4 h-14 w-full animate-pulse rounded bg-subtle" />
				</div>
				<div className="h-44 animate-pulse rounded-xl border border-hairline bg-surface" />
			</section>
		);
	}

	if (isError) {
		if (error instanceof CollectionNotFoundError) {
			return (
				<section className="rounded-xl border border-hairline bg-surface p-6 sm:p-8">
					<p className="text-xs font-semibold uppercase tracking-widest text-accent">
						404
					</p>
					<h1 className="mt-2 font-display text-2xl font-semibold text-ink">
						Chapbook not found
					</h1>
					<p className="mt-2 text-sm text-muted">
						This chapbook does not exist, is private, or is no longer available.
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
					Could not load chapbook
				</h1>
				<p className="mt-1.5 text-sm text-muted">
					{extractApiErrorMessage(
						error,
						"Unable to load this chapbook right now. Please try again.",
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

	const collection = data?.pages[0]?.data.collection;
	if (!collection) {
		return null;
	}

	const poems = data.pages.flatMap((page) => page.data.poems ?? []);
	const existingPoemIds = new Set(poems.map((p) => p.id));
	const isOwner =
		status === "authenticated" && user?.id === collection.owner.id;
	const currentCollectionId = collection.id;
	const currentOwnerUsername = collection.owner.username;

	async function refreshCollectionQueries() {
		await Promise.all([
			queryClient.invalidateQueries({
				queryKey: ["collection", collectionId],
			}),
			queryClient.invalidateQueries({
				queryKey: ["user-collections", currentOwnerUsername],
			}),
		]);
	}

	async function handleRemovePoem(poemId: string) {
		if (removingPoemId) {
			return;
		}
		setRemovingPoemId(poemId);
		setRemoveError(null);
		try {
			const result = await apiClient.DELETE(
				"/api/v1/collections/{collectionId}/poems/{poemId}",
				{
					params: {
						path: { collectionId: currentCollectionId, poemId },
					},
				},
			);
			if (result.error !== undefined) {
				setRemoveError(
					extractApiErrorMessage(
						result.error,
						"Unable to remove poem from chapbook.",
					),
				);
				return;
			}
			if (result.response && !result.response.ok) {
				setRemoveError(
					`Unable to remove poem (HTTP ${result.response.status}).`,
				);
				return;
			}
			await refreshCollectionQueries();
		} catch (err) {
			setRemoveError(
				extractApiErrorMessage(err, "Unable to remove poem from chapbook."),
			);
		} finally {
			setRemovingPoemId(null);
		}
	}

	return (
		<div className="space-y-6">
			<header className="rounded-xl border border-hairline bg-surface p-6">
				<div className="flex flex-wrap items-start justify-between gap-4">
					<div className="min-w-0 flex-1">
						<div className="flex flex-wrap items-center gap-2.5">
							<h1 className="bidi-plaintext font-display text-2xl font-semibold tracking-tight text-ink sm:text-3xl">
								{collection.name}
							</h1>
							{!collection.isPublic && (
								<span className="rounded-full border border-warning/30 bg-subtle px-2.5 py-0.5 text-xs font-medium text-warning">
									Private
								</span>
							)}
						</div>

						{collection.description && (
							<p className="bidi-plaintext mt-3 whitespace-pre-wrap break-words text-sm leading-relaxed text-muted">
								{collection.description}
							</p>
						)}

						<div className="mt-4 flex flex-wrap items-center gap-4 text-sm">
							<Link
								to={`/u/${collection.owner.username}`}
								className="inline-flex min-h-11 items-center gap-2 text-ink hover:text-accent"
							>
								<UserAvatar
									avatarUrl={collection.owner.avatarUrl}
									displayName={collection.owner.displayName}
									username={collection.owner.username}
									sizeClass="h-8 w-8"
									textClass="text-xs"
								/>
								<span>
									<span className="font-medium">
										{collection.owner.displayName}
									</span>{" "}
									<span className="text-xs text-muted">
										@{collection.owner.username}
									</span>
								</span>
							</Link>
							<span className="rounded-full border border-hairline bg-subtle px-3 py-1 text-xs text-muted">
								{collection.poemsCount}{" "}
								{collection.poemsCount === 1 ? "poem" : "poems"}
							</span>
						</div>
					</div>

					{isOwner && (
						<div className="flex flex-wrap items-center gap-2">
							<button
								type="button"
								onClick={() => setShowAddModal(true)}
								className="inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90"
							>
								Add poem
							</button>
							<button
								type="button"
								onClick={() => setShowEditModal(true)}
								className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-sm font-medium text-ink transition-colors hover:border-accent"
							>
								Edit
							</button>
							<button
								type="button"
								onClick={() => setShowDeleteModal(true)}
								className="inline-flex min-h-11 items-center rounded-lg border border-danger/30 bg-surface px-4 py-2 text-sm font-medium text-danger transition-colors hover:border-danger"
							>
								Delete
							</button>
						</div>
					)}
				</div>
			</header>

			{removeError && <FormAlert variant="error">{removeError}</FormAlert>}

			{poems.length === 0 ? (
				<section className="rounded-xl border border-hairline bg-surface p-6">
					<p className="text-sm font-medium text-ink">
						No poems in this chapbook yet.
					</p>
					<p className="mt-1 text-xs text-muted">
						{isOwner
							? "Add published poems from your catalog or by poem ID."
							: "The curator has not added any visible poems to this chapbook yet."}
					</p>
					{isOwner && (
						<button
							type="button"
							onClick={() => setShowAddModal(true)}
							className="mt-4 inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90"
						>
							Add your first poem
						</button>
					)}
				</section>
			) : (
				<div className="space-y-4">
					{poems.map((poem) => (
						<CollectionPoemCard
							key={poem.id}
							poem={poem}
							isOwner={isOwner}
							removing={removingPoemId === poem.id}
							onRemove={(id) => void handleRemovePoem(id)}
							onShare={(target) => setSharePoem(target)}
						/>
					))}

					{hasNextPage && (
						<div className="pt-2">
							<button
								type="button"
								onClick={() => void fetchNextPage()}
								disabled={isFetchingNextPage}
								className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-4 py-2 text-sm font-medium text-ink transition-colors hover:border-accent disabled:opacity-60"
							>
								{isFetchingNextPage ? "Loading more..." : "Load more"}
							</button>
						</div>
					)}
				</div>
			)}

			{isOwner && showAddModal && (
				<AddPoemModal
					collectionId={collection.id}
					existingPoemIds={existingPoemIds}
					onAdded={refreshCollectionQueries}
					onClose={() => setShowAddModal(false)}
				/>
			)}

			{isOwner && showEditModal && (
				<EditCollectionModal
					collection={collection}
					onSaved={refreshCollectionQueries}
					onClose={() => setShowEditModal(false)}
				/>
			)}

			{isOwner && showDeleteModal && (
				<DeleteCollectionModal
					collection={collection}
					onDeleted={async () => {
						await queryClient.invalidateQueries({
							queryKey: ["user-collections", collection.owner.username],
						});
						navigate(`/u/${collection.owner.username}`);
					}}
					onClose={() => setShowDeleteModal(false)}
				/>
			)}

			{sharePoem && (
				<ShareCardModal poem={sharePoem} onClose={() => setSharePoem(null)} />
			)}
		</div>
	);
}
