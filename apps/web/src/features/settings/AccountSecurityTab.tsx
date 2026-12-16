import { type PrivateUser, extractApiErrorDetail } from "@qafia/api-client";
import { type FormEvent, useEffect, useId, useRef, useState } from "react";
import { useNavigate } from "react-router";
import { useAuth } from "../../app/auth";
import { useApiClient, useTheme } from "../../app/providers";
import {
	FieldError,
	FormAlert,
	INPUT_CLASS,
	mapFieldErrors,
} from "../auth/AuthPrimitives";
import { loadGsiScript } from "../auth/GoogleAuthSection";

function utf8ByteLength(value: string): number {
	return new TextEncoder().encode(value).length;
}

export interface AccountSecurityTabProps {
	user: PrivateUser;
	googleClientId?: string;
	onMockDeleteGoogleCredential?: (
		triggerCredential: (idToken: string) => void,
	) => void;
}

export function AccountSecurityTab({
	user,
	googleClientId,
	onMockDeleteGoogleCredential,
}: AccountSecurityTabProps) {
	const apiClient = useApiClient();
	const navigate = useNavigate();
	const { setSession, refreshUser, clearLocalSession } = useAuth();
	const { resolvedTheme } = useTheme();

	const resolvedGoogleClientId = (
		googleClientId ??
		import.meta.env.VITE_GOOGLE_CLIENT_ID ??
		""
	).trim();

	const [resendState, setResendState] = useState<
		"idle" | "sending" | "sent" | "alreadyVerified" | "error"
	>("idle");
	const [resendError, setResendError] = useState<string | null>(null);

	const [currentPassword, setCurrentPassword] = useState("");
	const [newPassword, setNewPassword] = useState("");
	const [confirmPassword, setConfirmPassword] = useState("");
	const [passwordSubmitting, setPasswordSubmitting] = useState(false);
	const [passwordAlert, setPasswordAlert] = useState<string | null>(null);
	const [passwordSuccess, setPasswordSuccess] = useState<string | null>(null);
	const [passwordFieldErrors, setPasswordFieldErrors] = useState<
		Record<string, string>
	>({});

	const [deleteAck, setDeleteAck] = useState(false);
	const [deleteMethod, setDeleteMethod] = useState<"password" | "google">(
		"password",
	);
	const [deletePassword, setDeletePassword] = useState("");
	const [deleteGoogleToken, setDeleteGoogleToken] = useState("");
	const [deleteSubmitting, setDeleteSubmitting] = useState(false);
	const [deleteAlert, setDeleteAlert] = useState<string | null>(null);
	const [deleteFieldError, setDeleteFieldError] = useState<string | undefined>(
		undefined,
	);
	const googleDeleteContainerRef = useRef<HTMLDivElement | null>(null);

	const currentPasswordId = useId();
	const newPasswordId = useId();
	const confirmPasswordId = useId();
	const deleteAckId = useId();
	const deletePasswordId = useId();

	useEffect(() => {
		if (!resolvedGoogleClientId || deleteMethod !== "google") {
			return;
		}
		if (onMockDeleteGoogleCredential) {
			onMockDeleteGoogleCredential((token: string) => {
				setDeleteGoogleToken(token.trim());
				setDeleteFieldError(undefined);
				setDeleteAlert(null);
			});
			return;
		}

		let cancelled = false;
		async function initGoogleDeleteButton() {
			await loadGsiScript();
			if (cancelled || !googleDeleteContainerRef.current) {
				return;
			}
			const gsi = window.google?.accounts?.id;
			if (!gsi) {
				return;
			}
			googleDeleteContainerRef.current.innerHTML = "";
			gsi.initialize({
				client_id: resolvedGoogleClientId,
				callback: (response) => {
					if (response.credential) {
						setDeleteGoogleToken(response.credential.trim());
						setDeleteFieldError(undefined);
						setDeleteAlert(null);
					}
				},
			});
			gsi.renderButton(googleDeleteContainerRef.current, {
				theme: resolvedTheme === "dark" ? "filled_black" : "outline",
				size: "large",
				text: "continue_with",
				width: 320,
			});
		}

		void initGoogleDeleteButton().catch(() => {
			if (!cancelled) {
				setDeleteAlert(
					"Google verification could not be loaded. Use your password instead.",
				);
			}
		});

		return () => {
			cancelled = true;
		};
	}, [
		resolvedGoogleClientId,
		deleteMethod,
		resolvedTheme,
		onMockDeleteGoogleCredential,
	]);

	async function handleResendVerification() {
		setResendState("sending");
		setResendError(null);
		try {
			const result = await apiClient.POST("/api/v1/auth/resend-verification");
			if (result.error !== undefined) {
				setResendState("error");
				setResendError(
					extractApiErrorDetail(
						result.error,
						"Unable to resend verification email.",
					).message,
				);
				return;
			}
			if (result.data?.data?.alreadyVerified) {
				setResendState("alreadyVerified");
				await refreshUser();
				return;
			}
			if (result.data?.data?.sent) {
				setResendState("sent");
				return;
			}
			setResendState("error");
			setResendError("Unable to resend verification email.");
		} catch (err) {
			setResendState("error");
			setResendError(
				extractApiErrorDetail(err, "Unable to resend verification email.")
					.message,
			);
		}
	}

	async function handleChangePassword(event: FormEvent<HTMLFormElement>) {
		event.preventDefault();
		const nextErrors: Record<string, string> = {};

		if (!currentPassword) {
			nextErrors.currentPassword = "Enter your current password.";
		}
		const newBytes = utf8ByteLength(newPassword);
		if (newBytes < 8 || newBytes > 128) {
			nextErrors.newPassword = "New password must be 8–128 UTF-8 bytes.";
		}
		if (confirmPassword !== newPassword) {
			nextErrors.confirmPassword = "New passwords do not match.";
		}

		if (Object.keys(nextErrors).length > 0) {
			setPasswordFieldErrors(nextErrors);
			return;
		}

		setPasswordSubmitting(true);
		setPasswordAlert(null);
		setPasswordSuccess(null);
		setPasswordFieldErrors({});
		try {
			const result = await apiClient.POST("/api/v1/auth/change-password", {
				body: {
					currentPassword,
					newPassword,
				},
				credentials: "include",
			});
			if (result.data?.data) {
				setSession(result.data.data);
				setCurrentPassword("");
				setNewPassword("");
				setConfirmPassword("");
				setPasswordSuccess("Password updated.");
				return;
			}
			const detail = extractApiErrorDetail(
				result.error,
				"Unable to update password.",
			);
			setPasswordFieldErrors(mapFieldErrors(detail.fields));
			setPasswordAlert(detail.message);
		} catch (err) {
			setPasswordAlert(
				extractApiErrorDetail(err, "Unable to update password.").message,
			);
		} finally {
			setPasswordSubmitting(false);
		}
	}

	async function handleDeleteAccount(event: FormEvent<HTMLFormElement>) {
		event.preventDefault();
		setDeleteAlert(null);
		setDeleteFieldError(undefined);

		if (!deleteAck) {
			setDeleteAlert(
				"Confirm that you understand account deletion is permanent.",
			);
			return;
		}

		if (deleteMethod === "password" && !deletePassword) {
			setDeleteFieldError("Enter your current password to confirm deletion.");
			return;
		}
		if (deleteMethod === "google" && !deleteGoogleToken) {
			setDeleteFieldError(
				"Complete Google verification before deleting your account.",
			);
			return;
		}

		setDeleteSubmitting(true);
		try {
			const result = await apiClient.DELETE("/api/v1/users/me", {
				body:
					deleteMethod === "google"
						? { googleIdToken: deleteGoogleToken }
						: { password: deletePassword },
				credentials: "include",
			});
			if (
				result.error === undefined &&
				(!result.response || result.response.ok)
			) {
				navigate("/", { replace: true });
				clearLocalSession();
				return;
			}
			const detail = extractApiErrorDetail(
				result.error,
				"Unable to delete your account.",
			);
			const mapped = mapFieldErrors(detail.fields);
			if (mapped.password) {
				setDeleteFieldError(mapped.password);
			}
			setDeleteAlert(detail.message);
		} catch (err) {
			setDeleteAlert(
				extractApiErrorDetail(err, "Unable to delete your account.").message,
			);
		} finally {
			setDeleteSubmitting(false);
		}
	}

	return (
		<div className="space-y-8">
			<section className="rounded-xl border border-hairline bg-surface p-6">
				<h2 className="font-display text-xl font-semibold text-ink">
					Email &amp; Verification
				</h2>
				<div className="mt-4 flex flex-wrap items-center justify-between gap-4 rounded-xl border border-hairline bg-subtle p-4">
					<div className="min-w-0">
						<p className="truncate text-sm font-medium text-ink">
							{user.email}
						</p>
						<p className="mt-1 flex items-center gap-2 text-xs">
							<span className="text-muted">Status:</span>
							{user.emailVerified ? (
								<span className="rounded-full border border-success/30 bg-surface px-2.5 py-0.5 font-semibold text-success">
									Verified
								</span>
							) : (
								<span className="rounded-full border border-warning/30 bg-surface px-2.5 py-0.5 font-semibold text-warning">
									Unverified
								</span>
							)}
						</p>
					</div>

					{!user.emailVerified && (
						<button
							type="button"
							onClick={() => void handleResendVerification()}
							disabled={resendState === "sending"}
							className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-4 py-2 text-xs font-medium text-ink transition-colors hover:border-accent disabled:opacity-60"
						>
							{resendState === "sending"
								? "Sending..."
								: "Resend verification email"}
						</button>
					)}
				</div>

				{resendState === "sent" && (
					<div className="mt-3">
						<FormAlert variant="success">
							Verification email sent. Check your inbox.
						</FormAlert>
					</div>
				)}
				{resendState === "alreadyVerified" && (
					<div className="mt-3">
						<FormAlert variant="success">
							Your email address is already verified.
						</FormAlert>
					</div>
				)}
				{resendState === "error" && resendError && (
					<div className="mt-3">
						<FormAlert variant="error">{resendError}</FormAlert>
					</div>
				)}
			</section>

			<section className="rounded-xl border border-hairline bg-surface p-6">
				<h2 className="font-display text-xl font-semibold text-ink">
					Change Password
				</h2>
				<p className="mt-1 text-xs text-muted">
					Use a strong passphrase between 8 and 128 UTF-8 bytes.
				</p>

				<form
					onSubmit={(event) => void handleChangePassword(event)}
					noValidate
					className="mt-5 space-y-4"
				>
					{passwordAlert && (
						<FormAlert variant="error">{passwordAlert}</FormAlert>
					)}
					{passwordSuccess && (
						<FormAlert variant="success">{passwordSuccess}</FormAlert>
					)}

					<div>
						<label
							htmlFor={currentPasswordId}
							className="block text-sm font-medium text-ink"
						>
							Current password
						</label>
						<input
							id={currentPasswordId}
							type="password"
							autoComplete="current-password"
							value={currentPassword}
							onChange={(event) => setCurrentPassword(event.target.value)}
							aria-invalid={Boolean(passwordFieldErrors.currentPassword)}
							aria-describedby={
								passwordFieldErrors.currentPassword
									? `${currentPasswordId}-error`
									: undefined
							}
							className={`mt-1.5 min-h-11 ${INPUT_CLASS}`}
						/>
						<FieldError
							id={`${currentPasswordId}-error`}
							message={passwordFieldErrors.currentPassword}
						/>
					</div>

					<div>
						<label
							htmlFor={newPasswordId}
							className="block text-sm font-medium text-ink"
						>
							New password
						</label>
						<input
							id={newPasswordId}
							type="password"
							autoComplete="new-password"
							value={newPassword}
							onChange={(event) => setNewPassword(event.target.value)}
							aria-invalid={Boolean(passwordFieldErrors.newPassword)}
							aria-describedby={
								passwordFieldErrors.newPassword
									? `${newPasswordId}-error`
									: undefined
							}
							className={`mt-1.5 min-h-11 ${INPUT_CLASS}`}
						/>
						<FieldError
							id={`${newPasswordId}-error`}
							message={passwordFieldErrors.newPassword}
						/>
					</div>

					<div>
						<label
							htmlFor={confirmPasswordId}
							className="block text-sm font-medium text-ink"
						>
							Confirm new password
						</label>
						<input
							id={confirmPasswordId}
							type="password"
							autoComplete="new-password"
							value={confirmPassword}
							onChange={(event) => setConfirmPassword(event.target.value)}
							aria-invalid={Boolean(passwordFieldErrors.confirmPassword)}
							aria-describedby={
								passwordFieldErrors.confirmPassword
									? `${confirmPasswordId}-error`
									: undefined
							}
							className={`mt-1.5 min-h-11 ${INPUT_CLASS}`}
						/>
						<FieldError
							id={`${confirmPasswordId}-error`}
							message={passwordFieldErrors.confirmPassword}
						/>
					</div>

					<button
						type="submit"
						disabled={passwordSubmitting}
						className="inline-flex min-h-11 items-center justify-center rounded-lg bg-accent px-5 py-2.5 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
					>
						{passwordSubmitting ? "Updating..." : "Update password"}
					</button>
				</form>
			</section>

			<section className="rounded-xl border border-danger/30 bg-surface p-6">
				<h2 className="font-display text-xl font-semibold text-danger">
					Danger Zone — Delete Account
				</h2>
				<p className="mt-1 text-xs leading-relaxed text-muted">
					Permanently removes your Qafia profile, media assets, and active
					sessions. This action cannot be undone.
				</p>

				<form
					onSubmit={(event) => void handleDeleteAccount(event)}
					noValidate
					className="mt-5 space-y-4"
				>
					{deleteAlert && <FormAlert variant="error">{deleteAlert}</FormAlert>}

					<label
						htmlFor={deleteAckId}
						className="flex min-h-11 cursor-pointer items-start gap-2.5 text-sm text-ink"
					>
						<input
							id={deleteAckId}
							type="checkbox"
							checked={deleteAck}
							onChange={(event) => setDeleteAck(event.target.checked)}
							className="mt-1 h-4 w-4 shrink-0 accent-danger"
						/>
						<span>
							I understand this permanently deletes my account and cannot be
							undone.
						</span>
					</label>

					{resolvedGoogleClientId && (
						<div className="flex flex-wrap items-center gap-3">
							<button
								type="button"
								onClick={() => {
									setDeleteMethod((prev) =>
										prev === "password" ? "google" : "password",
									);
									setDeleteFieldError(undefined);
									setDeleteAlert(null);
								}}
								className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-3 py-2 text-xs font-medium text-ink transition-colors hover:border-accent"
							>
								{deleteMethod === "password"
									? "Confirm with Google instead"
									: "Confirm with password instead"}
							</button>
						</div>
					)}

					{deleteMethod === "password" ? (
						<div>
							<label
								htmlFor={deletePasswordId}
								className="block text-sm font-medium text-ink"
							>
								Confirm with current password
							</label>
							<input
								id={deletePasswordId}
								type="password"
								autoComplete="current-password"
								value={deletePassword}
								onChange={(event) => setDeletePassword(event.target.value)}
								aria-invalid={Boolean(deleteFieldError)}
								aria-describedby={
									deleteFieldError ? `${deletePasswordId}-error` : undefined
								}
								className={`mt-1.5 min-h-11 ${INPUT_CLASS}`}
							/>
							<FieldError
								id={`${deletePasswordId}-error`}
								message={deleteFieldError}
							/>
						</div>
					) : (
						<div className="space-y-3 rounded-xl border border-hairline bg-subtle p-4">
							<p className="text-xs text-muted">
								Verify with a fresh Google sign-in token to authorize account
								deletion.
							</p>
							<div
								ref={googleDeleteContainerRef}
								data-testid="google-delete-button"
								className="flex min-h-11 items-center"
							/>
							{deleteGoogleToken && (
								<FormAlert variant="success">
									Google verification token ready.
								</FormAlert>
							)}
							{deleteFieldError && (
								<p role="alert" className="text-xs font-medium text-danger">
									{deleteFieldError}
								</p>
							)}
						</div>
					)}

					<button
						type="submit"
						disabled={deleteSubmitting}
						className="inline-flex min-h-11 items-center justify-center rounded-lg bg-danger px-5 py-2.5 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
					>
						{deleteSubmitting ? "Deleting account..." : "Delete account"}
					</button>
				</form>
			</section>
		</div>
	);
}
