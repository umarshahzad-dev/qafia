import {
	type Collection,
	type Poem,
	extractApiErrorDetail,
	extractApiErrorMessage,
} from "@qafia/api-client";
import { useQuery } from "@tanstack/react-query";
import {
	type FormEvent,
	type ReactNode,
	useEffect,
	useId,
	useState,
} from "react";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import { poemDirection, poemTitleFontClass } from "../../shared/poetry";
import { FieldError, FormAlert, mapFieldErrors } from "../auth/AuthPrimitives";

function ModalFrame({
	title,
	onClose,
	children,
}: {
	title: string;
	onClose: () => void;
	children: ReactNode;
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
				className="static m-0 max-h-[90vh] w-full max-w-lg overflow-y-auto rounded-xl border border-hairline bg-surface p-6 text-ink shadow-lg"
			>
				<div className="flex items-start justify-between gap-4 border-b border-hairline pb-4">
					<h2
						id={titleId}
						className="font-display text-xl font-semibold text-ink"
					>
						{title}
					</h2>
					<button
						type="button"
						onClick={onClose}
						aria-label="Close dialog"
						className="inline-flex min-h-11 min-w-11 items-center justify-center rounded-lg border border-hairline bg-subtle px-3 text-sm font-medium text-ink transition-colors hover:border-accent"
					>
						Close
					</button>
				</div>
				<div className="mt-5">{children}</div>
			</dialog>
		</div>
	);
}

export function AddPoemModal({
	collectionId,
	existingPoemIds,
	onAdded,
	onClose,
}: {
	collectionId: string;
	existingPoemIds: Set<string>;
	onAdded: () => Promise<void> | void;
	onClose: () => void;
}) {
	const apiClient = useApiClient();
	const { user } = useAuth();
	const [manualPoemId, setManualPoemId] = useState("");
	const [actionError, setActionError] = useState<string | null>(null);
	const [manualFieldError, setManualFieldError] = useState<string | undefined>(
		undefined,
	);
	const [addingId, setAddingId] = useState<string | null>(null);
	const poemInputId = useId();
	const poemErrId = useId();

	const {
		data: myPoems,
		error,
		isPending,
		isError,
		refetch,
	} = useQuery<Poem[], unknown>({
		queryKey: ["my-published-poems-picker", user?.id ?? "guest"],
		queryFn: async () => {
			const result = await apiClient.GET("/api/v1/poems/mine", {
				params: {
					query: { status: "published", limit: 50 },
				},
			});
			if (result.error !== undefined) {
				throw result.error;
			}
			if (result.response && !result.response.ok) {
				throw new Error(
					`Unable to load your poems (HTTP ${result.response.status}).`,
				);
			}
			return result.data?.data ?? [];
		},
	});

	async function addByPoemId(targetPoemId: string, fromManualInput: boolean) {
		const trimmed = targetPoemId.trim();
		if (!trimmed) {
			if (fromManualInput) {
				setManualFieldError("Please enter a poem ID.");
			}
			return;
		}
		setAddingId(trimmed);
		setActionError(null);
		if (fromManualInput) {
			setManualFieldError(undefined);
		}
		try {
			const result = await apiClient.POST(
				"/api/v1/collections/{collectionId}/poems",
				{
					params: { path: { collectionId } },
					body: { poemId: trimmed },
				},
			);
			if (result.error !== undefined) {
				const detail = extractApiErrorDetail(result.error);
				const mapped = mapFieldErrors(detail.fields);
				if (fromManualInput && mapped.poemId) {
					setManualFieldError(mapped.poemId);
				} else {
					setActionError(detail.message);
				}
				return;
			}
			if (result.response && !result.response.ok) {
				setActionError(`Unable to add poem (HTTP ${result.response.status}).`);
				return;
			}
			await onAdded();
			if (fromManualInput) {
				setManualPoemId("");
			}
			onClose();
		} catch (err) {
			setActionError(extractApiErrorMessage(err, "Unable to add poem."));
		} finally {
			setAddingId(null);
		}
	}

	function handleManualSubmit(event: FormEvent<HTMLFormElement>) {
		event.preventDefault();
		void addByPoemId(manualPoemId, true);
	}

	return (
		<ModalFrame title="Add poem to chapbook" onClose={onClose}>
			<div className="space-y-6">
				{actionError && <FormAlert variant="error">{actionError}</FormAlert>}

				<div className="space-y-3">
					<h3 className="text-xs font-semibold uppercase tracking-wider text-muted">
						Your published poems
					</h3>
					{isPending ? (
						<div aria-busy="true" className="space-y-2">
							<div className="h-14 animate-pulse rounded-lg bg-subtle" />
							<div className="h-14 animate-pulse rounded-lg bg-subtle" />
						</div>
					) : isError ? (
						<div className="rounded-lg border border-danger/30 bg-canvas p-4">
							<p className="text-xs text-danger">
								{extractApiErrorMessage(error, "Unable to load your poems.")}
							</p>
							<button
								type="button"
								onClick={() => void refetch()}
								className="mt-2 inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-3 py-1.5 text-xs font-medium text-ink hover:border-accent"
							>
								Retry
							</button>
						</div>
					) : (myPoems ?? []).length === 0 ? (
						<p className="rounded-lg border border-hairline bg-canvas p-4 text-xs text-muted">
							You have no published poems yet. You can still curate another
							poet&apos;s published poem by ID below.
						</p>
					) : (
						<ul className="max-h-60 space-y-2 overflow-y-auto pr-1">
							{(myPoems ?? []).map((poem) => {
								const alreadyIn = existingPoemIds.has(poem.id);
								const isAddingThis = addingId === poem.id;
								return (
									<li
										key={poem.id}
										className="flex items-center justify-between gap-3 rounded-lg border border-hairline bg-canvas p-3"
									>
										<div className="min-w-0">
											<p
												lang={poem.language}
												dir={poemDirection(poem.language)}
												className={`bidi-plaintext ${poemTitleFontClass(poem.language)} truncate text-sm font-medium text-ink`}
											>
												{poem.title}
											</p>
											<p className="text-xs uppercase text-muted">
												{poem.language}
											</p>
										</div>
										<button
											type="button"
											disabled={alreadyIn || addingId !== null}
											onClick={() => void addByPoemId(poem.id, false)}
											className="inline-flex min-h-11 shrink-0 items-center rounded-lg border border-hairline bg-surface px-3.5 py-2 text-xs font-medium text-ink transition-colors hover:border-accent disabled:opacity-50"
										>
											{alreadyIn ? "Added" : isAddingThis ? "Adding..." : "Add"}
										</button>
									</li>
								);
							})}
						</ul>
					)}
				</div>

				<form
					onSubmit={handleManualSubmit}
					noValidate
					className="space-y-3 border-t border-hairline pt-5"
				>
					<label
						htmlFor={poemInputId}
						className="block text-xs font-semibold uppercase tracking-wider text-muted"
					>
						Or add any published poem by ID
					</label>
					<div className="flex flex-col gap-2 sm:flex-row">
						<input
							id={poemInputId}
							type="text"
							value={manualPoemId}
							onChange={(e) => setManualPoemId(e.target.value)}
							placeholder="UUIDv7 poem ID"
							aria-invalid={Boolean(manualFieldError)}
							aria-describedby={manualFieldError ? poemErrId : undefined}
							className="min-h-11 flex-1 rounded-lg border border-hairline bg-canvas px-3.5 py-2 text-sm text-ink placeholder:text-muted focus:border-accent focus:outline-none"
						/>
						<button
							type="submit"
							disabled={addingId !== null}
							className="inline-flex min-h-11 items-center justify-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-50"
						>
							{addingId !== null ? "Adding..." : "Add by ID"}
						</button>
					</div>
					<FieldError id={poemErrId} message={manualFieldError} />
				</form>
			</div>
		</ModalFrame>
	);
}

export function EditCollectionModal({
	collection,
	onSaved,
	onClose,
}: {
	collection: Collection;
	onSaved: () => Promise<void> | void;
	onClose: () => void;
}) {
	const apiClient = useApiClient();
	const [name, setName] = useState(collection.name);
	const [description, setDescription] = useState(collection.description);
	const [isPublic, setIsPublic] = useState(collection.isPublic);
	const [formError, setFormError] = useState<string | null>(null);
	const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
	const [saving, setSaving] = useState(false);

	const nameId = useId();
	const descId = useId();
	const publicId = useId();
	const nameErrId = useId();
	const descErrId = useId();

	async function handleSubmit(event: FormEvent<HTMLFormElement>) {
		event.preventDefault();
		if (saving) {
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

		setSaving(true);
		setFormError(null);
		setFieldErrors({});
		try {
			const result = await apiClient.PATCH(
				"/api/v1/collections/{collectionId}",
				{
					params: { path: { collectionId: collection.id } },
					body: {
						name: trimmedName,
						description: trimmedDesc,
						isPublic,
					},
				},
			);
			if (result.error !== undefined) {
				const detail = extractApiErrorDetail(result.error);
				setFieldErrors(mapFieldErrors(detail.fields));
				setFormError(detail.message);
				return;
			}
			if (result.response && !result.response.ok) {
				setFormError(
					`Unable to update collection (HTTP ${result.response.status}).`,
				);
				return;
			}
			await onSaved();
			onClose();
		} catch (err) {
			setFormError(extractApiErrorMessage(err, "Unable to update collection."));
		} finally {
			setSaving(false);
		}
	}

	return (
		<ModalFrame title="Edit chapbook" onClose={onClose}>
			<form
				onSubmit={(e) => void handleSubmit(e)}
				noValidate
				className="space-y-4"
			>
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
						maxLength={80}
						disabled={saving}
						aria-invalid={Boolean(fieldErrors.name)}
						aria-describedby={fieldErrors.name ? nameErrId : undefined}
						className="mt-1.5 min-h-11 w-full rounded-lg border border-hairline bg-canvas px-3.5 py-2.5 text-sm text-ink focus:border-accent focus:outline-none disabled:opacity-60"
					/>
					<FieldError id={nameErrId} message={fieldErrors.name} />
				</div>

				<div>
					<label
						htmlFor={descId}
						className="block text-sm font-medium text-ink"
					>
						Description
					</label>
					<textarea
						id={descId}
						rows={3}
						value={description}
						onChange={(e) => setDescription(e.target.value)}
						maxLength={300}
						disabled={saving}
						aria-invalid={Boolean(fieldErrors.description)}
						aria-describedby={fieldErrors.description ? descErrId : undefined}
						className="mt-1.5 w-full rounded-lg border border-hairline bg-canvas px-3.5 py-2.5 text-sm text-ink focus:border-accent focus:outline-none disabled:opacity-60"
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
						disabled={saving}
						className="h-4 w-4 rounded border-hairline accent-accent"
					/>
					<span>Public chapbook (visible on your profile)</span>
				</label>

				<div className="flex flex-wrap justify-end gap-3 pt-2">
					<button
						type="button"
						onClick={onClose}
						disabled={saving}
						className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-sm font-medium text-ink hover:border-accent"
					>
						Cancel
					</button>
					<button
						type="submit"
						disabled={saving}
						className="inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-50"
					>
						{saving ? "Saving..." : "Save changes"}
					</button>
				</div>
			</form>
		</ModalFrame>
	);
}

export function DeleteCollectionModal({
	collection,
	onDeleted,
	onClose,
}: {
	collection: Collection;
	onDeleted: () => Promise<void> | void;
	onClose: () => void;
}) {
	const apiClient = useApiClient();
	const [deleting, setDeleting] = useState(false);
	const [errorMsg, setErrorMsg] = useState<string | null>(null);

	async function handleConfirmDelete() {
		if (deleting) {
			return;
		}
		setDeleting(true);
		setErrorMsg(null);
		try {
			const result = await apiClient.DELETE(
				"/api/v1/collections/{collectionId}",
				{
					params: { path: { collectionId: collection.id } },
				},
			);
			if (result.error !== undefined) {
				setErrorMsg(
					extractApiErrorMessage(result.error, "Unable to delete collection."),
				);
				return;
			}
			if (result.response && !result.response.ok) {
				setErrorMsg(
					`Unable to delete collection (HTTP ${result.response.status}).`,
				);
				return;
			}
			await onDeleted();
		} catch (err) {
			setErrorMsg(extractApiErrorMessage(err, "Unable to delete collection."));
		} finally {
			setDeleting(false);
		}
	}

	return (
		<ModalFrame title="Delete chapbook?" onClose={onClose}>
			<div className="space-y-4">
				{errorMsg && <FormAlert variant="error">{errorMsg}</FormAlert>}
				<p className="text-sm leading-relaxed text-muted">
					This permanently deletes{" "}
					<span className="bidi-plaintext font-semibold text-ink">
						{collection.name}
					</span>{" "}
					and removes its curated list. The poems themselves remain untouched.
				</p>
				<div className="flex flex-wrap justify-end gap-3 pt-2">
					<button
						type="button"
						onClick={onClose}
						disabled={deleting}
						className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-sm font-medium text-ink hover:border-accent"
					>
						Cancel
					</button>
					<button
						type="button"
						onClick={() => void handleConfirmDelete()}
						disabled={deleting}
						className="inline-flex min-h-11 items-center rounded-lg bg-danger px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-50"
					>
						{deleting ? "Deleting..." : "Confirm delete"}
					</button>
				</div>
			</div>
		</ModalFrame>
	);
}
