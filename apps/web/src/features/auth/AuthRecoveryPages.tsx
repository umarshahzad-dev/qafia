import { type ApiClient, extractApiErrorDetail } from "@qafia/api-client";
import { type FormEvent, useEffect, useId, useState } from "react";
import { Link, useSearchParams } from "react-router";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import {
	AuthCard,
	FieldError,
	FormAlert,
	INPUT_CLASS,
	mapFieldErrors,
} from "./AuthPrimitives";

type VerifyOutcome =
	| { status: "verified" }
	| { status: "error"; message: string };

const inFlightVerifications = new WeakMap<
	ApiClient,
	Map<string, Promise<VerifyOutcome>>
>();

function verifyEmailOnce(
	apiClient: ApiClient,
	token: string,
): Promise<VerifyOutcome> {
	let tokenMap = inFlightVerifications.get(apiClient);
	if (!tokenMap) {
		tokenMap = new Map();
		inFlightVerifications.set(apiClient, tokenMap);
	}
	const existing = tokenMap.get(token);
	if (existing) {
		return existing;
	}

	const promise = (async (): Promise<VerifyOutcome> => {
		try {
			const result = await apiClient.POST("/api/v1/auth/verify-email", {
				body: { token },
			});
			if (result.data?.data?.verified) {
				return { status: "verified" };
			}
			return {
				status: "error",
				message: extractApiErrorDetail(
					result.error,
					"This verification link is invalid or has expired.",
				).message,
			};
		} catch (err) {
			return {
				status: "error",
				message: extractApiErrorDetail(
					err,
					"Unable to verify your email right now. Please try again.",
				).message,
			};
		} finally {
			tokenMap?.delete(token);
		}
	})();

	tokenMap.set(token, promise);
	return promise;
}

export function VerifyEmailPage() {
	const apiClient = useApiClient();
	const { status: authStatus, refreshUser } = useAuth();
	const [searchParams] = useSearchParams();
	const token = searchParams.get("token")?.trim() ?? "";

	const [outcome, setOutcome] = useState<{ status: "loading" } | VerifyOutcome>(
		() =>
			token
				? { status: "loading" }
				: {
						status: "error",
						message:
							"Verification token is missing. Open the full link from your verification email.",
					},
	);
	const [resendStatus, setResendStatus] = useState<
		"idle" | "sending" | "sent" | "error"
	>("idle");
	const [resendMessage, setResendMessage] = useState<string | null>(null);

	useEffect(() => {
		if (!token) {
			setOutcome({
				status: "error",
				message:
					"Verification token is missing. Open the full link from your verification email.",
			});
			return;
		}

		let cancelled = false;
		setOutcome({ status: "loading" });

		void verifyEmailOnce(apiClient, token).then((result) => {
			if (cancelled) {
				return;
			}
			setOutcome(result);
		});

		return () => {
			cancelled = true;
		};
	}, [apiClient, token]);

	useEffect(() => {
		if (outcome.status === "verified" && authStatus === "authenticated") {
			void refreshUser();
		}
	}, [outcome.status, authStatus, refreshUser]);

	async function handleResend() {
		setResendStatus("sending");
		setResendMessage(null);
		try {
			const result = await apiClient.POST("/api/v1/auth/resend-verification");
			if (result.error !== undefined) {
				setResendStatus("error");
				setResendMessage(
					extractApiErrorDetail(
						result.error,
						"Unable to resend verification email.",
					).message,
				);
				return;
			}
			if (result.data?.data?.alreadyVerified) {
				await refreshUser();
			}
			setResendStatus("sent");
			setResendMessage("Verification email sent. Check your inbox.");
		} catch (err) {
			setResendStatus("error");
			setResendMessage(
				extractApiErrorDetail(err, "Unable to resend verification email.")
					.message,
			);
		}
	}

	return (
		<AuthCard
			eyebrow="Verification"
			title="Verify your email"
			subtitle="Confirming your email unlocks publishing, comments, likes, and AI analysis."
			headingId="verify-email-heading"
		>
			{outcome.status === "loading" ? (
				<output
					aria-busy="true"
					className="block rounded-xl border border-hairline bg-subtle p-4 text-sm text-muted"
				>
					Verifying your email address...
				</output>
			) : outcome.status === "verified" ? (
				<div className="space-y-4">
					<FormAlert variant="success">
						Your email address has been verified.
					</FormAlert>
					<div className="flex flex-wrap items-center gap-3">
						<Link
							to={authStatus === "authenticated" ? "/" : "/login"}
							className="inline-flex min-h-11 items-center rounded-lg bg-accent px-5 py-2.5 text-sm font-medium text-surface transition-opacity hover:opacity-90"
						>
							{authStatus === "authenticated" ? "Continue to Qafia" : "Sign in"}
						</Link>
					</div>
				</div>
			) : (
				<div className="space-y-4">
					<FormAlert variant="error">{outcome.message}</FormAlert>

					{resendStatus === "sent" && resendMessage && (
						<FormAlert variant="success">{resendMessage}</FormAlert>
					)}
					{resendStatus === "error" && resendMessage && (
						<FormAlert variant="error">{resendMessage}</FormAlert>
					)}

					<div className="flex flex-wrap items-center gap-3">
						{authStatus === "authenticated" ? (
							<button
								type="button"
								onClick={() => void handleResend()}
								disabled={resendStatus === "sending"}
								className="inline-flex min-h-11 items-center rounded-lg bg-accent px-5 py-2.5 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
							>
								{resendStatus === "sending"
									? "Sending..."
									: "Resend verification email"}
							</button>
						) : (
							<Link
								to="/login"
								className="inline-flex min-h-11 items-center rounded-lg bg-accent px-5 py-2.5 text-sm font-medium text-surface transition-opacity hover:opacity-90"
							>
								Sign in to request a new link
							</Link>
						)}
						<Link
							to="/"
							className="inline-flex min-h-11 items-center text-sm font-medium text-muted underline underline-offset-4 hover:text-ink"
						>
							Back to Home
						</Link>
					</div>
				</div>
			)}
		</AuthCard>
	);
}

export function ForgotPasswordPage() {
	const apiClient = useApiClient();
	const [email, setEmail] = useState("");
	const [emailError, setEmailError] = useState<string | undefined>();
	const [submitting, setSubmitting] = useState(false);
	const [sentMessage, setSentMessage] = useState<string | null>(null);
	const [errorMessage, setErrorMessage] = useState<string | null>(null);

	const emailId = useId();

	async function handleSubmit(event: FormEvent<HTMLFormElement>) {
		event.preventDefault();
		const cleanEmail = email.trim();
		if (!cleanEmail || !cleanEmail.includes("@")) {
			setEmailError("Enter a valid email address.");
			return;
		}

		setSubmitting(true);
		setEmailError(undefined);
		setSentMessage(null);
		setErrorMessage(null);
		try {
			const result = await apiClient.POST("/api/v1/auth/forgot-password", {
				body: { email: cleanEmail },
			});
			if (result.error !== undefined) {
				const detail = extractApiErrorDetail(
					result.error,
					"Unable to process your request right now.",
				);
				const mapped = mapFieldErrors(detail.fields);
				setEmailError(mapped.email);
				setErrorMessage(detail.message);
				return;
			}
			setSentMessage(
				result.data?.data?.message?.trim() ||
					"If an account matches that email, a password reset link has been sent.",
			);
		} catch (err) {
			setErrorMessage(
				extractApiErrorDetail(err, "Unable to process your request right now.")
					.message,
			);
		} finally {
			setSubmitting(false);
		}
	}

	return (
		<AuthCard
			eyebrow="Account Recovery"
			title="Forgot your password?"
			subtitle="Enter your account email and we will send a 30-minute reset link if it exists."
			headingId="forgot-password-heading"
		>
			{sentMessage && <FormAlert variant="success">{sentMessage}</FormAlert>}
			{errorMessage && <FormAlert variant="error">{errorMessage}</FormAlert>}

			<form
				onSubmit={(event) => void handleSubmit(event)}
				noValidate
				className="space-y-4"
			>
				<div>
					<label
						htmlFor={emailId}
						className="block text-sm font-medium text-ink"
					>
						Email
					</label>
					<input
						id={emailId}
						type="email"
						autoComplete="email"
						value={email}
						onChange={(event) => setEmail(event.target.value)}
						aria-invalid={Boolean(emailError)}
						aria-describedby={emailError ? `${emailId}-error` : undefined}
						placeholder="poet@example.com"
						className={`mt-1.5 min-h-11 ${INPUT_CLASS}`}
					/>
					<FieldError id={`${emailId}-error`} message={emailError} />
				</div>

				<button
					type="submit"
					disabled={submitting}
					className="inline-flex min-h-11 w-full items-center justify-center rounded-lg bg-accent px-5 py-2.5 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
				>
					{submitting ? "Sending link..." : "Send reset link"}
				</button>
			</form>

			<p className="border-t border-hairline pt-4 text-center text-sm text-muted">
				Remembered your password?{" "}
				<Link
					to="/login"
					className="font-medium text-accent underline underline-offset-4 hover:opacity-80"
				>
					Sign in
				</Link>
			</p>
		</AuthCard>
	);
}

export function ResetPasswordPage() {
	const apiClient = useApiClient();
	const { clearSession } = useAuth();
	const [searchParams] = useSearchParams();
	const token = searchParams.get("token")?.trim() ?? "";

	const [newPassword, setNewPassword] = useState("");
	const [confirmPassword, setConfirmPassword] = useState("");
	const [submitting, setSubmitting] = useState(false);
	const [resetComplete, setResetComplete] = useState(false);
	const [errorMessage, setErrorMessage] = useState<string | null>(null);
	const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});

	const newPasswordId = useId();
	const confirmPasswordId = useId();

	async function handleSubmit(event: FormEvent<HTMLFormElement>) {
		event.preventDefault();
		const nextErrors: Record<string, string> = {};

		if (newPassword.length < 8 || newPassword.length > 128) {
			nextErrors.newPassword = "Password must be 8–128 characters.";
		}
		if (confirmPassword !== newPassword) {
			nextErrors.confirmPassword = "Passwords do not match.";
		}

		if (Object.keys(nextErrors).length > 0) {
			setFieldErrors(nextErrors);
			return;
		}

		setSubmitting(true);
		setErrorMessage(null);
		setFieldErrors({});
		try {
			const result = await apiClient.POST("/api/v1/auth/reset-password", {
				body: {
					token,
					newPassword,
				},
			});
			if (result.data?.data?.reset) {
				clearSession();
				setResetComplete(true);
				return;
			}
			const detail = extractApiErrorDetail(
				result.error,
				"This reset link is invalid or has expired.",
			);
			setFieldErrors(mapFieldErrors(detail.fields));
			setErrorMessage(detail.message);
		} catch (err) {
			setErrorMessage(
				extractApiErrorDetail(err, "Unable to reset your password right now.")
					.message,
			);
		} finally {
			setSubmitting(false);
		}
	}

	return (
		<AuthCard
			eyebrow="Account Recovery"
			title="Set a new password"
			subtitle="Resetting your password signs out all active sessions across devices."
			headingId="reset-password-heading"
		>
			{!token ? (
				<div className="space-y-4">
					<FormAlert variant="error">
						Password reset token is missing. Request a new password reset link.
					</FormAlert>
					<Link
						to="/forgot-password"
						className="inline-flex min-h-11 items-center rounded-lg bg-accent px-5 py-2.5 text-sm font-medium text-surface transition-opacity hover:opacity-90"
					>
						Request a new reset link
					</Link>
				</div>
			) : resetComplete ? (
				<div className="space-y-4">
					<FormAlert variant="success">
						Your password has been reset. You can now sign in with your new
						password.
					</FormAlert>
					<Link
						to="/login"
						className="inline-flex min-h-11 items-center rounded-lg bg-accent px-5 py-2.5 text-sm font-medium text-surface transition-opacity hover:opacity-90"
					>
						Sign in
					</Link>
				</div>
			) : (
				<>
					{errorMessage && (
						<FormAlert variant="error">
							<p>{errorMessage}</p>
							<p className="mt-2">
								<Link
									to="/forgot-password"
									className="font-medium underline underline-offset-4 hover:opacity-80"
								>
									Request a new reset link
								</Link>
							</p>
						</FormAlert>
					)}

					<form
						onSubmit={(event) => void handleSubmit(event)}
						noValidate
						className="space-y-4"
					>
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
								aria-invalid={Boolean(fieldErrors.newPassword)}
								aria-describedby={
									fieldErrors.newPassword
										? `${newPasswordId}-error`
										: `${newPasswordId}-hint`
								}
								className={`mt-1.5 min-h-11 ${INPUT_CLASS}`}
							/>
							<p
								id={`${newPasswordId}-hint`}
								className="mt-1 text-xs text-muted"
							>
								Minimum 8 characters.
							</p>
							<FieldError
								id={`${newPasswordId}-error`}
								message={fieldErrors.newPassword}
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
								aria-invalid={Boolean(fieldErrors.confirmPassword)}
								aria-describedby={
									fieldErrors.confirmPassword
										? `${confirmPasswordId}-error`
										: undefined
								}
								className={`mt-1.5 min-h-11 ${INPUT_CLASS}`}
							/>
							<FieldError
								id={`${confirmPasswordId}-error`}
								message={fieldErrors.confirmPassword}
							/>
						</div>

						<button
							type="submit"
							disabled={submitting}
							className="inline-flex min-h-11 w-full items-center justify-center rounded-lg bg-accent px-5 py-2.5 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
						>
							{submitting ? "Updating password..." : "Update password"}
						</button>
					</form>
				</>
			)}
		</AuthCard>
	);
}
