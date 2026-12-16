import { type PrivateUser, extractApiErrorDetail } from "@qafia/api-client";
import { useQueryClient } from "@tanstack/react-query";
import {
	type ChangeEvent,
	type FormEvent,
	useEffect,
	useId,
	useState,
} from "react";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import {
	FieldError,
	FormAlert,
	INPUT_CLASS,
	USERNAME_PATTERN,
	mapFieldErrors,
} from "../auth/AuthPrimitives";
import { UserAvatar } from "../profile/UserAvatar";

const ALLOWED_IMAGE_MIME_TYPES = new Set([
	"image/jpeg",
	"image/png",
	"image/webp",
]);

const MAX_AVATAR_BYTES = 2 * 1024 * 1024;
const MAX_COVER_BYTES = 5 * 1024 * 1024;

type MediaPurpose = "avatar" | "cover";

function runeLength(value: string): number {
	return Array.from(value).length;
}

export function ProfileMediaTab({ user }: { user: PrivateUser }) {
	const apiClient = useApiClient();
	const queryClient = useQueryClient();
	const { updateUser } = useAuth();

	const [uploadingPurpose, setUploadingPurpose] = useState<MediaPurpose | null>(
		null,
	);
	const [mediaError, setMediaError] = useState<string | null>(null);
	const [mediaSuccess, setMediaSuccess] = useState<string | null>(null);

	const [displayName, setDisplayName] = useState(user.displayName);
	const [bio, setBio] = useState(user.bio);
	const [location, setLocation] = useState(user.location);
	const [influences, setInfluences] = useState<string[]>(
		() => user.influences ?? [],
	);
	const [influenceDraft, setInfluenceDraft] = useState("");
	const [influenceError, setInfluenceError] = useState<string | null>(null);
	const [profileSubmitting, setProfileSubmitting] = useState(false);
	const [profileAlert, setProfileAlert] = useState<string | null>(null);
	const [profileSuccess, setProfileSuccess] = useState<string | null>(null);
	const [profileFieldErrors, setProfileFieldErrors] = useState<
		Record<string, string>
	>({});

	const [username, setUsername] = useState(user.username);
	const [usernameSubmitting, setUsernameSubmitting] = useState(false);
	const [usernameAlert, setUsernameAlert] = useState<string | null>(null);
	const [usernameSuccess, setUsernameSuccess] = useState<string | null>(null);
	const [usernameError, setUsernameError] = useState<string | undefined>(
		undefined,
	);

	useEffect(() => {
		setDisplayName(user.displayName);
		setBio(user.bio);
		setLocation(user.location);
		setInfluences(user.influences ?? []);
	}, [user.displayName, user.bio, user.location, user.influences]);

	useEffect(() => {
		setUsername(user.username);
	}, [user.username]);

	const avatarInputId = useId();
	const coverInputId = useId();
	const displayNameId = useId();
	const bioId = useId();
	const locationId = useId();
	const influenceInputId = useId();
	const usernameId = useId();

	async function handleMediaUpload(
		purpose: MediaPurpose,
		event: ChangeEvent<HTMLInputElement>,
	) {
		const input = event.currentTarget;
		const file = input.files?.[0];
		input.value = "";
		if (!file) {
			return;
		}

		setMediaError(null);
		setMediaSuccess(null);

		if (!ALLOWED_IMAGE_MIME_TYPES.has(file.type)) {
			setMediaError("Only JPEG, PNG, and WebP images are allowed.");
			return;
		}

		const maxBytes = purpose === "avatar" ? MAX_AVATAR_BYTES : MAX_COVER_BYTES;
		const maxLabel = purpose === "avatar" ? "2 MB" : "5 MB";
		if (file.size <= 0 || file.size > maxBytes) {
			setMediaError(
				`${purpose === "avatar" ? "Avatar" : "Cover"} image must be between 1 byte and ${maxLabel}.`,
			);
			return;
		}

		setUploadingPurpose(purpose);
		try {
			const presignRes = await apiClient.POST("/api/v1/media/presign", {
				body: {
					purpose,
					contentType: file.type,
					sizeBytes: file.size,
				},
			});
			if (presignRes.error !== undefined || !presignRes.data?.data) {
				setMediaError(
					extractApiErrorDetail(
						presignRes.error,
						"Unable to prepare image upload.",
					).message,
				);
				return;
			}

			const presign = presignRes.data.data;
			const putResponse = await globalThis.fetch(presign.uploadUrl, {
				method: presign.method || "PUT",
				headers: presign.headers,
				body: file,
			});
			if (!putResponse.ok) {
				setMediaError("Direct storage upload failed. Please try again.");
				return;
			}

			const confirmRes = await apiClient.POST(
				"/api/v1/media/{mediaId}/confirm",
				{
					params: { path: { mediaId: presign.mediaId } },
				},
			);
			if (confirmRes.error !== undefined || !confirmRes.data?.data) {
				setMediaError(
					extractApiErrorDetail(
						confirmRes.error,
						"Unable to verify uploaded image.",
					).message,
				);
				return;
			}

			const confirmed = confirmRes.data.data;
			const updatedUser: PrivateUser = {
				...user,
				...(purpose === "avatar"
					? { avatarUrl: confirmed.url }
					: { coverUrl: confirmed.url }),
			};
			updateUser(updatedUser);
			await queryClient.invalidateQueries({
				queryKey: ["profile", user.username.toLowerCase()],
			});
			setMediaSuccess(
				purpose === "avatar" ? "Avatar updated." : "Cover image updated.",
			);
		} catch (err) {
			setMediaError(
				extractApiErrorDetail(err, "Unable to upload image. Please try again.")
					.message,
			);
		} finally {
			setUploadingPurpose(null);
		}
	}

	function handleAddInfluence() {
		const trimmed = influenceDraft.trim();
		setInfluenceError(null);
		if (!trimmed) {
			return;
		}
		if (runeLength(trimmed) > 50) {
			setInfluenceError("Each influence must be 50 characters or fewer.");
			return;
		}
		if (influences.length >= 10) {
			setInfluenceError("You can add up to 10 literary influences.");
			return;
		}
		if (
			influences.some((item) => item.toLowerCase() === trimmed.toLowerCase())
		) {
			setInfluenceError("That influence is already listed.");
			return;
		}
		setInfluences((prev) => [...prev, trimmed]);
		setInfluenceDraft("");
	}

	function handleRemoveInfluence(target: string) {
		setInfluences((prev) => prev.filter((item) => item !== target));
		setInfluenceError(null);
	}

	async function handleProfileSubmit(event: FormEvent<HTMLFormElement>) {
		event.preventDefault();
		const nextErrors: Record<string, string> = {};
		const cleanDisplayName = displayName.trim();
		const cleanBio = bio.trim();
		const cleanLocation = location.trim();

		const displayLen = runeLength(cleanDisplayName);
		if (displayLen < 1 || displayLen > 60) {
			nextErrors.displayName = "Display name must be 1 to 60 characters.";
		}
		if (runeLength(cleanBio) > 300) {
			nextErrors.bio = "Bio must be 300 characters or fewer.";
		}
		if (runeLength(cleanLocation) > 100) {
			nextErrors.location = "Location must be 100 characters or fewer.";
		}
		if (influences.length > 10) {
			nextErrors.influences = "You can list up to 10 influences.";
		}

		if (Object.keys(nextErrors).length > 0) {
			setProfileFieldErrors(nextErrors);
			return;
		}

		setProfileSubmitting(true);
		setProfileAlert(null);
		setProfileSuccess(null);
		setProfileFieldErrors({});
		try {
			const result = await apiClient.PATCH("/api/v1/users/me", {
				body: {
					displayName: cleanDisplayName,
					bio: cleanBio,
					location: cleanLocation,
					influences,
				},
			});
			if (result.data?.data) {
				updateUser(result.data.data);
				await queryClient.invalidateQueries({
					queryKey: ["profile", result.data.data.username.toLowerCase()],
				});
				setProfileSuccess("Profile details saved.");
				return;
			}
			const detail = extractApiErrorDetail(
				result.error,
				"Unable to save profile details.",
			);
			setProfileFieldErrors(mapFieldErrors(detail.fields));
			setProfileAlert(detail.message);
		} catch (err) {
			setProfileAlert(
				extractApiErrorDetail(err, "Unable to save profile details.").message,
			);
		} finally {
			setProfileSubmitting(false);
		}
	}

	const cleanUsername = username.trim().toLowerCase();
	const usernameUnchanged = cleanUsername === user.username.toLowerCase();

	async function handleUsernameSubmit(event: FormEvent<HTMLFormElement>) {
		event.preventDefault();
		setUsernameAlert(null);
		setUsernameSuccess(null);
		setUsernameError(undefined);

		if (usernameUnchanged) {
			return;
		}
		if (!USERNAME_PATTERN.test(cleanUsername)) {
			setUsernameError(
				"Username must be 3–30 lowercase letters, numbers, or underscores.",
			);
			return;
		}

		const previousUsername = user.username.toLowerCase();
		setUsernameSubmitting(true);
		try {
			const result = await apiClient.PATCH("/api/v1/users/me/username", {
				body: { username: cleanUsername },
			});
			if (result.data?.data) {
				const updated = result.data.data;
				updateUser(updated);
				await Promise.all([
					queryClient.invalidateQueries({
						queryKey: ["profile", previousUsername],
					}),
					queryClient.invalidateQueries({
						queryKey: ["profile", updated.username.toLowerCase()],
					}),
				]);
				setUsernameSuccess(`Username updated to @${updated.username}.`);
				return;
			}
			const detail = extractApiErrorDetail(
				result.error,
				"Unable to update username.",
			);
			const mapped = mapFieldErrors(detail.fields);
			if (mapped.username) {
				setUsernameError(mapped.username);
			} else if (detail.code === "USERNAME_TAKEN") {
				setUsernameError(detail.message);
			}
			setUsernameAlert(detail.message);
		} catch (err) {
			setUsernameAlert(
				extractApiErrorDetail(err, "Unable to update username.").message,
			);
		} finally {
			setUsernameSubmitting(false);
		}
	}

	const bioCount = runeLength(bio);

	return (
		<div className="space-y-8">
			<section className="rounded-xl border border-hairline bg-surface p-6">
				<h2 className="font-display text-xl font-semibold text-ink">
					Profile Media
				</h2>
				<p className="mt-1 text-xs text-muted">
					Upload JPEG, PNG, or WebP images. Avatar max 2 MB; cover max 5 MB.
				</p>

				<div className="mt-4 space-y-3">
					{mediaError && <FormAlert variant="error">{mediaError}</FormAlert>}
					{mediaSuccess && (
						<FormAlert variant="success">{mediaSuccess}</FormAlert>
					)}
				</div>

				<div className="mt-5 space-y-6">
					<div className="overflow-hidden rounded-xl border border-hairline bg-subtle">
						{user.coverUrl ? (
							<img
								src={user.coverUrl}
								alt={`${user.displayName} cover preview`}
								className="h-32 w-full object-cover sm:h-40"
							/>
						) : (
							<div className="flex h-32 items-center justify-center text-xs text-muted sm:h-40">
								No cover image set
							</div>
						)}
					</div>

					<div className="flex flex-wrap items-center justify-between gap-4">
						<div className="flex items-center gap-4">
							<UserAvatar
								avatarUrl={user.avatarUrl}
								displayName={user.displayName}
								username={user.username}
								sizeClass="h-16 w-16"
								textClass="text-lg"
							/>
							<div>
								<p className="text-sm font-medium text-ink">
									Avatar &amp; Cover
								</p>
								<p className="text-xs text-muted">
									{uploadingPurpose === "avatar"
										? "Uploading avatar..."
										: uploadingPurpose === "cover"
											? "Uploading cover..."
											: "Shown on your public poet profile."}
								</p>
							</div>
						</div>

						<div className="flex flex-wrap items-center gap-3">
							<label
								htmlFor={avatarInputId}
								className="inline-flex min-h-11 cursor-pointer items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-xs font-medium text-ink transition-colors hover:border-accent"
							>
								{uploadingPurpose === "avatar"
									? "Uploading avatar..."
									: "Upload avatar"}
								<input
									id={avatarInputId}
									type="file"
									accept="image/jpeg,image/png,image/webp"
									disabled={uploadingPurpose !== null}
									onChange={(event) => void handleMediaUpload("avatar", event)}
									className="sr-only"
								/>
							</label>

							<label
								htmlFor={coverInputId}
								className="inline-flex min-h-11 cursor-pointer items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-xs font-medium text-ink transition-colors hover:border-accent"
							>
								{uploadingPurpose === "cover"
									? "Uploading cover..."
									: "Upload cover"}
								<input
									id={coverInputId}
									type="file"
									accept="image/jpeg,image/png,image/webp"
									disabled={uploadingPurpose !== null}
									onChange={(event) => void handleMediaUpload("cover", event)}
									className="sr-only"
								/>
							</label>
						</div>
					</div>
				</div>
			</section>

			<section className="rounded-xl border border-hairline bg-surface p-6">
				<h2 className="font-display text-xl font-semibold text-ink">
					Profile Details
				</h2>
				<p className="mt-1 text-xs text-muted">
					Visible on your public poet profile at /u/{user.username}.
				</p>

				<form
					onSubmit={(event) => void handleProfileSubmit(event)}
					noValidate
					className="mt-5 space-y-4"
				>
					{profileAlert && (
						<FormAlert variant="error">{profileAlert}</FormAlert>
					)}
					{profileSuccess && (
						<FormAlert variant="success">{profileSuccess}</FormAlert>
					)}

					<div>
						<label
							htmlFor={displayNameId}
							className="block text-sm font-medium text-ink"
						>
							Display name
						</label>
						<input
							id={displayNameId}
							type="text"
							value={displayName}
							onChange={(event) => setDisplayName(event.target.value)}
							aria-invalid={Boolean(profileFieldErrors.displayName)}
							aria-describedby={
								profileFieldErrors.displayName
									? `${displayNameId}-error`
									: undefined
							}
							className={`mt-1.5 min-h-11 ${INPUT_CLASS}`}
						/>
						<FieldError
							id={`${displayNameId}-error`}
							message={profileFieldErrors.displayName}
						/>
					</div>

					<div>
						<div className="flex items-center justify-between gap-2">
							<label
								htmlFor={bioId}
								className="block text-sm font-medium text-ink"
							>
								Bio
							</label>
							<span
								className={[
									"text-xs",
									bioCount > 300 ? "font-medium text-danger" : "text-muted",
								].join(" ")}
							>
								{bioCount}/300
							</span>
						</div>
						<textarea
							id={bioId}
							rows={3}
							value={bio}
							onChange={(event) => setBio(event.target.value)}
							aria-invalid={Boolean(profileFieldErrors.bio)}
							aria-describedby={
								profileFieldErrors.bio ? `${bioId}-error` : undefined
							}
							placeholder="Share your poetic traditions, meter interests, or languages..."
							className={`bidi-plaintext mt-1.5 min-h-24 ${INPUT_CLASS}`}
						/>
						<FieldError
							id={`${bioId}-error`}
							message={profileFieldErrors.bio}
						/>
					</div>

					<div>
						<label
							htmlFor={locationId}
							className="block text-sm font-medium text-ink"
						>
							Location
						</label>
						<input
							id={locationId}
							type="text"
							value={location}
							onChange={(event) => setLocation(event.target.value)}
							aria-invalid={Boolean(profileFieldErrors.location)}
							aria-describedby={
								profileFieldErrors.location ? `${locationId}-error` : undefined
							}
							placeholder="Lahore, Istanbul, Dhaka..."
							className={`bidi-plaintext mt-1.5 min-h-11 ${INPUT_CLASS}`}
						/>
						<FieldError
							id={`${locationId}-error`}
							message={profileFieldErrors.location}
						/>
					</div>

					<div>
						<label
							htmlFor={influenceInputId}
							className="block text-sm font-medium text-ink"
						>
							Literary influences ({influences.length}/10)
						</label>
						<div className="mt-1.5 flex gap-2">
							<input
								id={influenceInputId}
								type="text"
								value={influenceDraft}
								onChange={(event) => setInfluenceDraft(event.target.value)}
								onKeyDown={(event) => {
									if (event.key === "Enter") {
										event.preventDefault();
										handleAddInfluence();
									}
								}}
								placeholder="Add a poet or tradition (e.g. Ghalib)"
								className={`bidi-plaintext min-h-11 flex-1 ${INPUT_CLASS}`}
							/>
							<button
								type="button"
								onClick={handleAddInfluence}
								disabled={influences.length >= 10}
								className="inline-flex min-h-11 shrink-0 items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-xs font-medium text-ink transition-colors hover:border-accent disabled:opacity-50"
							>
								Add
							</button>
						</div>
						<FieldError
							id={`${influenceInputId}-error`}
							message={influenceError ?? profileFieldErrors.influences}
						/>

						{influences.length > 0 && (
							<ul className="mt-3 flex flex-wrap gap-2">
								{influences.map((tag) => (
									<li
										key={tag}
										className="inline-flex items-center gap-1.5 rounded-full border border-hairline bg-subtle px-3 py-1 text-xs text-ink"
									>
										<span className="bidi-plaintext">{tag}</span>
										<button
											type="button"
											onClick={() => handleRemoveInfluence(tag)}
											aria-label={`Remove ${tag}`}
											className="inline-flex h-5 w-5 items-center justify-center rounded-full text-muted transition-colors hover:bg-surface hover:text-danger"
										>
											×
										</button>
									</li>
								))}
							</ul>
						)}
					</div>

					<button
						type="submit"
						disabled={profileSubmitting}
						className="inline-flex min-h-11 items-center justify-center rounded-lg bg-accent px-5 py-2.5 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
					>
						{profileSubmitting ? "Saving..." : "Save profile"}
					</button>
				</form>
			</section>

			<section className="rounded-xl border border-hairline bg-surface p-6">
				<h2 className="font-display text-xl font-semibold text-ink">
					Username Handle
				</h2>
				<p className="mt-1 text-xs text-muted">
					3–30 lowercase letters, numbers, or underscores. Updating your handle
					changes your /u/ profile URL.
				</p>

				<form
					onSubmit={(event) => void handleUsernameSubmit(event)}
					noValidate
					className="mt-5 space-y-4"
				>
					{usernameAlert && (
						<FormAlert variant="error">{usernameAlert}</FormAlert>
					)}
					{usernameSuccess && (
						<FormAlert variant="success">{usernameSuccess}</FormAlert>
					)}

					<div>
						<label
							htmlFor={usernameId}
							className="block text-sm font-medium text-ink"
						>
							Username
						</label>
						<input
							id={usernameId}
							type="text"
							autoComplete="username"
							value={username}
							onChange={(event) =>
								setUsername(event.target.value.toLowerCase())
							}
							aria-invalid={Boolean(usernameError)}
							aria-describedby={
								usernameError ? `${usernameId}-error` : undefined
							}
							className={`mt-1.5 min-h-11 ${INPUT_CLASS}`}
						/>
						<FieldError id={`${usernameId}-error`} message={usernameError} />
					</div>

					<button
						type="submit"
						disabled={usernameSubmitting || usernameUnchanged}
						className="inline-flex min-h-11 items-center justify-center rounded-lg bg-accent px-5 py-2.5 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-50"
					>
						{usernameSubmitting ? "Updating..." : "Update username"}
					</button>
				</form>
			</section>
		</div>
	);
}
