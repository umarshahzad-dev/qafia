import {
	type Collection,
	type Pagination,
	extractApiErrorDetail,
	extractApiErrorMessage,
} from "@qafia/api-client";
import { useInfiniteQuery, useQueryClient } from "@tanstack/react-query";
import { type FormEvent, useId, useState } from "react";
import { Link, useNavigate } from "react-router";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import { FieldError, FormAlert, mapFieldErrors } from "../auth/AuthPrimitives";

interface CollectionsPageData {
	data: Collection[];
	pagination: Pagination;
}

export interface ProfileCollectionsTabProps {
	username: string;
	isOwner: boolean;
}

export function ProfileCollectionsTab({
	username,
	isOwner,
}: ProfileCollectionsTabProps) {
	const apiClient = useApiClient();
	const { user } = useAuth();
	const navigate = useNavigate();
	const queryClient = useQueryClient();
	const normalizedUsername = username.trim().toLowerCase();

	const [showCreateForm, setShowCreateForm] = useState(false);
	const [name, setName] = useState("");
	const [description, setDescription] = useState("");
	const [isPublic, setIsPublic] = useState(true);
	const [formError, setFormError] = useState<string | null>(null);
	const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
	const [submitting, setSubmitting] = useState(false);

	const nameId = useId();
	const descId = useId();
	const publicId = useId();
	const nameErrId = useId();
	const descErrId = useId();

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
	} = useInfiniteQuery<CollectionsPageData, unknown>({
		queryKey: ["user-collections", normalizedUsername, user?.id ?? "guest"],
		enabled: normalizedUsername.length > 0,
		initialPageParam: undefined as string | undefined,
		queryFn: async ({ pageParam }) => {
			const cursor = typeof pageParam === "string" ? pageParam : undefined;
			const result = await apiClient.GET(
				"/api/v1/users/{username}/collections",
				{
					params: {
						path: { username: normalizedUsername },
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
					`Unable to load collections (HTTP ${result.response.status}).`,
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

	const collections = data?.pages.flatMap((page) => page.data) ?? [];
	const isVerified = Boolean(user?.emailVerified);

	async function handleCreateSubmit(event: FormEvent<HTMLFormElement>) {
		event.preventDefault();
		if (!isVerified || submitting) {
			return;
		}
		const trimmedName = name.trim();
		const trimmedDesc = description.trim();
		const localErrors: Record<string, string> = {};
		if (trimmedName.length < 1 || trimmedName.length > 80) {
			localErrors.name = "Must be between 1 and 80 characters.";
		}
		if (trimmedDesc.length > 300) {
			localErrors.description = "Must be at most 300 characters.";
		}
		if (Object.keys(localErrors).length > 0) {
			setFieldErrors(localErrors);
			setFormError("Please fix the highlighted fields.");
			return;
		}

		setSubmitting(true);
		setFormError(null);
		setFieldErrors({});

		try {
			const result = await apiClient.POST("/api/v1/collections", {
				body: {
					name: trimmedName,
					description: trimmedDesc,
					isPublic,
				},
			});
			if (result.error !== undefined) {
				const detail = extractApiErrorDetail(result.error);
				const mapped = mapFieldErrors(detail.fields);
				setFieldErrors(mapped);
				setFormError(
					mapped.collections ??
						detail.message ??
						"Unable to create collection.",
				);
				return;
			}
			const created = result.data?.data;
			if (!created) {
				setFormError("Collection response was missing.");
				return;
			}
			await queryClient.invalidateQueries({
				queryKey: ["user-collections", normalizedUsername],
			});
			navigate(`/collections/${created.id}`);
		} catch (err) {
			setFormError(extractApiErrorMessage(err, "Unable to create collection."));
		} finally {
			setSubmitting(false);
		}
	}

	return (
		<div className="space-y-5">
			{isOwner && (
				<div className="flex flex-wrap items-center justify-between gap-3">
					<p className="text-xs text-muted">
						Curate published poems into public or private chapbooks (up to 50).
					</p>
					<button
						type="button"
						onClick={() => {
							setShowCreateForm((prev) => !prev);
							setFormError(null);
							setFieldErrors({});
						}}
						aria-expanded={showCreateForm}
						className="inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90"
					>
						{showCreateForm ? "Cancel" : "New collection"}
					</button>
				</div>
			)}

			{isOwner && showCreateForm && (
				<form
					onSubmit={(e) => void handleCreateSubmit(e)}
					noValidate
					className="space-y-4 rounded-xl border border-hairline bg-canvas p-5"
				>
					<h2 className="font-display text-lg font-semibold text-ink">
						Create a chapbook
					</h2>

					{!isVerified && (
						<FormAlert variant="warning">
							Verify your email address before creating a collection.
						</FormAlert>
					)}

					{formError && <FormAlert variant="error">{formError}</FormAlert>}

					<div>
						<label
							htmlFor={nameId}
							className="block text-sm font-medium text-ink"
						>
							Title
						</label>
						<input
							id={nameId}
							type="text"
							value={name}
							onChange={(e) => setName(e.target.value)}
							disabled={!isVerified || submitting}
							maxLength={80}
							placeholder="e.g. Autumn Ghazals"
							aria-invalid={Boolean(fieldErrors.name)}
							aria-describedby={fieldErrors.name ? nameErrId : undefined}
							className="mt-1.5 min-h-11 w-full rounded-lg border border-hairline bg-surface px-3.5 py-2.5 text-sm text-ink placeholder:text-muted focus:border-accent focus:outline-none disabled:opacity-60"
						/>
						<FieldError id={nameErrId} message={fieldErrors.name} />
					</div>

					<div>
						<label
							htmlFor={descId}
							className="block text-sm font-medium text-ink"
						>
							Description <span className="text-xs text-muted">(optional)</span>
						</label>
						<textarea
							id={descId}
							rows={3}
							value={description}
							onChange={(e) => setDescription(e.target.value)}
							disabled={!isVerified || submitting}
							maxLength={300}
							placeholder="Short note about this chapbook..."
							aria-invalid={Boolean(fieldErrors.description)}
							aria-describedby={fieldErrors.description ? descErrId : undefined}
							className="mt-1.5 w-full rounded-lg border border-hairline bg-surface px-3.5 py-2.5 text-sm text-ink placeholder:text-muted focus:border-accent focus:outline-none disabled:opacity-60"
						/>
						<FieldError id={descErrId} message={fieldErrors.description} />
					</div>

					<label
						htmlFor={publicId}
						className="inline-flex min-h-11 cursor-pointer items-center gap-2.5 text-sm text-ink"
					>
						<input
							id={publicId}
							type="checkbox"
							checked={isPublic}
							onChange={(e) => setIsPublic(e.target.checked)}
							disabled={!isVerified || submitting}
							className="h-4 w-4 rounded border-hairline accent-accent"
						/>
						<span>Public chapbook (visible on your profile)</span>
					</label>

					<div className="flex flex-wrap items-center gap-3 pt-1">
						<button
							type="submit"
							disabled={!isVerified || submitting}
							className="inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-50"
						>
							{submitting ? "Creating..." : "Create chapbook"}
						</button>
					</div>
				</form>
			)}

			{isPending ? (
				<div
					aria-busy="true"
					aria-label="Loading collections"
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
						Could not load collections
					</p>
					<p className="mt-1 text-xs text-muted">
						{extractApiErrorMessage(
							error,
							"Unable to load chapbooks right now. Please try again.",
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
			) : collections.length === 0 ? (
				<div className="rounded-xl border border-hairline bg-canvas p-6">
					<p className="text-sm font-medium text-ink">
						{isOwner
							? "No chapbooks or collections yet."
							: "No public chapbooks yet."}
					</p>
					<p className="mt-1 text-xs text-muted">
						{isOwner
							? "Gather your favorite verses into a curated chapbook to share or keep private."
							: `@${normalizedUsername} has not published any public chapbooks yet.`}
					</p>
					{isOwner && !showCreateForm && (
						<button
							type="button"
							onClick={() => setShowCreateForm(true)}
							className="mt-4 inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-4 py-2 text-sm font-medium text-ink transition-colors hover:border-accent"
						>
							Create your first chapbook
						</button>
					)}
				</div>
			) : (
				<div className="space-y-3">
					<ul className="space-y-3">
						{collections.map((col) => (
							<li key={col.id}>
								<Link
									to={`/collections/${col.id}`}
									className="block rounded-xl border border-hairline bg-canvas p-4 transition-colors hover:border-accent"
								>
									<div className="flex flex-wrap items-start justify-between gap-2">
										<h3 className="bidi-plaintext font-display text-lg font-semibold text-ink">
											{col.name}
										</h3>
										<div className="flex items-center gap-2">
											{!col.isPublic && (
												<span className="rounded-full border border-warning/30 bg-surface px-2.5 py-0.5 text-xs font-medium text-warning">
													Private
												</span>
											)}
											<span className="rounded-full border border-hairline bg-surface px-2.5 py-0.5 text-xs text-muted">
												{col.poemsCount}{" "}
												{col.poemsCount === 1 ? "poem" : "poems"}
											</span>
										</div>
									</div>
									{col.description && (
										<p className="bidi-plaintext mt-1.5 whitespace-pre-wrap break-words text-sm text-muted">
											{col.description}
										</p>
									)}
								</Link>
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
	);
}
