import { extractApiErrorDetail } from "@qafia/api-client";
import { type FormEvent, useId, useState } from "react";
import { Link, Navigate, useNavigate, useSearchParams } from "react-router";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import {
	AuthCard,
	ConsentCheckboxes,
	FieldError,
	FormAlert,
	INPUT_CLASS,
	LanguagePreferencesFields,
	USERNAME_PATTERN,
	mapFieldErrors,
	safeNextPath,
} from "./AuthPrimitives";
import { GoogleAuthSection } from "./GoogleAuthSection";

export function LoginPage({
	googleClientId,
	onMockGoogleCredential,
}: {
	googleClientId?: string;
	onMockGoogleCredential?: (trigger: (idToken: string) => void) => void;
}) {
	const apiClient = useApiClient();
	const navigate = useNavigate();
	const [searchParams] = useSearchParams();
	const { status, setSession } = useAuth();

	const nextPath = safeNextPath(searchParams.get("next"));

	const [email, setEmail] = useState("");
	const [password, setPassword] = useState("");
	const [submitting, setSubmitting] = useState(false);
	const [alertMessage, setAlertMessage] = useState<string | null>(null);
	const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});

	const emailId = useId();
	const passwordId = useId();

	if (status === "authenticated") {
		return <Navigate to={nextPath} replace />;
	}

	async function handleSubmit(event: FormEvent<HTMLFormElement>) {
		event.preventDefault();
		const nextErrors: Record<string, string> = {};
		const cleanEmail = email.trim();

		if (!cleanEmail || !cleanEmail.includes("@")) {
			nextErrors.email = "Enter a valid email address.";
		}
		if (!password) {
			nextErrors.password = "Enter your password.";
		}

		if (Object.keys(nextErrors).length > 0) {
			setFieldErrors(nextErrors);
			return;
		}

		setSubmitting(true);
		setAlertMessage(null);
		setFieldErrors({});
		try {
			const result = await apiClient.POST("/api/v1/auth/login", {
				body: {
					email: cleanEmail,
					password,
				},
				credentials: "include",
			});
			if (result.data?.data) {
				setSession(result.data.data);
				navigate(nextPath, { replace: true });
				return;
			}
			const detail = extractApiErrorDetail(
				result.error,
				"Unable to sign in. Please try again.",
			);
			setFieldErrors(mapFieldErrors(detail.fields));
			setAlertMessage(detail.message);
		} catch (err) {
			setAlertMessage(
				extractApiErrorDetail(err, "Unable to sign in. Please try again.")
					.message,
			);
		} finally {
			setSubmitting(false);
		}
	}

	return (
		<AuthCard
			eyebrow="Account"
			title="Sign in to Qafia"
			subtitle="Return to your poems, reading languages, and literary circles."
			headingId="login-heading"
		>
			{alertMessage && <FormAlert variant="error">{alertMessage}</FormAlert>}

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
						aria-invalid={Boolean(fieldErrors.email)}
						aria-describedby={
							fieldErrors.email ? `${emailId}-error` : undefined
						}
						placeholder="poet@example.com"
						className={`mt-1.5 min-h-11 ${INPUT_CLASS}`}
					/>
					<FieldError id={`${emailId}-error`} message={fieldErrors.email} />
				</div>

				<div>
					<div className="flex items-center justify-between gap-2">
						<label
							htmlFor={passwordId}
							className="block text-sm font-medium text-ink"
						>
							Password
						</label>
						<Link
							to="/forgot-password"
							className="text-xs font-medium text-accent underline underline-offset-4 hover:opacity-80"
						>
							Forgot password?
						</Link>
					</div>
					<input
						id={passwordId}
						type="password"
						autoComplete="current-password"
						value={password}
						onChange={(event) => setPassword(event.target.value)}
						aria-invalid={Boolean(fieldErrors.password)}
						aria-describedby={
							fieldErrors.password ? `${passwordId}-error` : undefined
						}
						className={`mt-1.5 min-h-11 ${INPUT_CLASS}`}
					/>
					<FieldError
						id={`${passwordId}-error`}
						message={fieldErrors.password}
					/>
				</div>

				<button
					type="submit"
					disabled={submitting}
					className="inline-flex min-h-11 w-full items-center justify-center rounded-lg bg-accent px-5 py-2.5 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
				>
					{submitting ? "Signing in..." : "Sign in"}
				</button>
			</form>

			<GoogleAuthSection
				mode="login"
				nextPath={nextPath}
				clientId={googleClientId}
				onMockCredential={onMockGoogleCredential}
			/>

			<p className="border-t border-hairline pt-4 text-center text-sm text-muted">
				New to Qafia?{" "}
				<Link
					to="/register"
					className="font-medium text-accent underline underline-offset-4 hover:opacity-80"
				>
					Create an account
				</Link>
			</p>
		</AuthCard>
	);
}

export function RegisterPage({
	googleClientId,
	onMockGoogleCredential,
}: {
	googleClientId?: string;
	onMockGoogleCredential?: (trigger: (idToken: string) => void) => void;
}) {
	const apiClient = useApiClient();
	const navigate = useNavigate();
	const { status, setSession } = useAuth();

	const [email, setEmail] = useState("");
	const [username, setUsername] = useState("");
	const [displayName, setDisplayName] = useState("");
	const [password, setPassword] = useState("");
	const [selectedLanguages, setSelectedLanguages] = useState<string[]>([]);
	const [primaryLanguage, setPrimaryLanguage] = useState("");
	const [ageConfirmed, setAgeConfirmed] = useState(false);
	const [termsAccepted, setTermsAccepted] = useState(false);

	const [submitting, setSubmitting] = useState(false);
	const [alertMessage, setAlertMessage] = useState<string | null>(null);
	const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});

	const emailId = useId();
	const usernameId = useId();
	const displayNameId = useId();
	const passwordId = useId();

	if (status === "authenticated") {
		return <Navigate to="/" replace />;
	}

	async function handleSubmit(event: FormEvent<HTMLFormElement>) {
		event.preventDefault();
		const nextErrors: Record<string, string> = {};
		const cleanEmail = email.trim();
		const cleanUsername = username.trim().toLowerCase();
		const cleanDisplayName = displayName.trim();

		if (!cleanEmail || !cleanEmail.includes("@")) {
			nextErrors.email = "Enter a valid email address.";
		}
		if (!USERNAME_PATTERN.test(cleanUsername)) {
			nextErrors.username =
				"Username must be 3–30 lowercase letters, numbers, or underscores.";
		}
		if (cleanDisplayName.length < 1 || cleanDisplayName.length > 60) {
			nextErrors.displayName = "Display name must be 1–60 characters.";
		}
		if (password.length < 8 || password.length > 128) {
			nextErrors.password = "Password must be 8–128 characters.";
		}
		if (selectedLanguages.length < 1 || selectedLanguages.length > 5) {
			nextErrors.selectedLanguages = "Select between 1 and 5 languages.";
		}
		if (!primaryLanguage || !selectedLanguages.includes(primaryLanguage)) {
			nextErrors.primaryLanguage =
				"Primary language must be one of your selected languages.";
		}
		if (!ageConfirmed) {
			nextErrors.ageConfirmed = "You must confirm you are at least 13.";
		}
		if (!termsAccepted) {
			nextErrors.termsAccepted =
				"You must accept the Terms of Service and Privacy Policy.";
		}

		if (Object.keys(nextErrors).length > 0) {
			setFieldErrors(nextErrors);
			return;
		}

		setSubmitting(true);
		setAlertMessage(null);
		setFieldErrors({});
		try {
			const result = await apiClient.POST("/api/v1/auth/register", {
				body: {
					email: cleanEmail,
					username: cleanUsername,
					displayName: cleanDisplayName,
					password,
					primaryLanguage,
					selectedLanguages,
					ageConfirmed,
					termsAccepted,
				},
				credentials: "include",
			});
			if (result.data?.data) {
				setSession(result.data.data);
				navigate("/", { replace: true });
				return;
			}
			const detail = extractApiErrorDetail(
				result.error,
				"Unable to create your account. Please try again.",
			);
			setFieldErrors(mapFieldErrors(detail.fields));
			setAlertMessage(detail.message);
		} catch (err) {
			setAlertMessage(
				extractApiErrorDetail(
					err,
					"Unable to create your account. Please try again.",
				).message,
			);
		} finally {
			setSubmitting(false);
		}
	}

	return (
		<AuthCard
			eyebrow="Join Qafia"
			title="Create your poet account"
			subtitle="Read and publish poetry across scripts while keeping full copyright over your work."
			headingId="register-heading"
		>
			{alertMessage && <FormAlert variant="error">{alertMessage}</FormAlert>}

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
						aria-invalid={Boolean(fieldErrors.email)}
						aria-describedby={
							fieldErrors.email ? `${emailId}-error` : undefined
						}
						placeholder="poet@example.com"
						className={`mt-1.5 min-h-11 ${INPUT_CLASS}`}
					/>
					<FieldError id={`${emailId}-error`} message={fieldErrors.email} />
				</div>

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
						onChange={(event) => setUsername(event.target.value)}
						aria-invalid={Boolean(fieldErrors.username)}
						aria-describedby={
							fieldErrors.username
								? `${usernameId}-error`
								: `${usernameId}-hint`
						}
						placeholder="mir_taqi"
						className={`mt-1.5 min-h-11 ${INPUT_CLASS}`}
					/>
					<p id={`${usernameId}-hint`} className="mt-1 text-xs text-muted">
						3–30 lowercase letters, numbers, or underscores.
					</p>
					<FieldError
						id={`${usernameId}-error`}
						message={fieldErrors.username}
					/>
				</div>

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
						autoComplete="name"
						value={displayName}
						onChange={(event) => setDisplayName(event.target.value)}
						aria-invalid={Boolean(fieldErrors.displayName)}
						aria-describedby={
							fieldErrors.displayName ? `${displayNameId}-error` : undefined
						}
						placeholder="Mir Taqi"
						className={`mt-1.5 min-h-11 ${INPUT_CLASS}`}
					/>
					<FieldError
						id={`${displayNameId}-error`}
						message={fieldErrors.displayName}
					/>
				</div>

				<div>
					<label
						htmlFor={passwordId}
						className="block text-sm font-medium text-ink"
					>
						Password
					</label>
					<input
						id={passwordId}
						type="password"
						autoComplete="new-password"
						value={password}
						onChange={(event) => setPassword(event.target.value)}
						aria-invalid={Boolean(fieldErrors.password)}
						aria-describedby={
							fieldErrors.password
								? `${passwordId}-error`
								: `${passwordId}-hint`
						}
						className={`mt-1.5 min-h-11 ${INPUT_CLASS}`}
					/>
					<p id={`${passwordId}-hint`} className="mt-1 text-xs text-muted">
						Minimum 8 characters.
					</p>
					<FieldError
						id={`${passwordId}-error`}
						message={fieldErrors.password}
					/>
				</div>

				<LanguagePreferencesFields
					selectedLanguages={selectedLanguages}
					primaryLanguage={primaryLanguage}
					onChange={(nextSelected, nextPrimary) => {
						setSelectedLanguages(nextSelected);
						setPrimaryLanguage(nextPrimary);
					}}
					selectedError={fieldErrors.selectedLanguages}
					primaryError={fieldErrors.primaryLanguage}
				/>

				<ConsentCheckboxes
					ageConfirmed={ageConfirmed}
					termsAccepted={termsAccepted}
					onAgeChange={setAgeConfirmed}
					onTermsChange={setTermsAccepted}
					ageError={fieldErrors.ageConfirmed}
					termsError={fieldErrors.termsAccepted}
				/>

				<button
					type="submit"
					disabled={submitting}
					className="inline-flex min-h-11 w-full items-center justify-center rounded-lg bg-accent px-5 py-2.5 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
				>
					{submitting ? "Creating account..." : "Create account"}
				</button>
			</form>

			<GoogleAuthSection
				mode="register"
				nextPath="/"
				clientId={googleClientId}
				onMockCredential={onMockGoogleCredential}
			/>

			<p className="border-t border-hairline pt-4 text-center text-sm text-muted">
				Already have an account?{" "}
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
