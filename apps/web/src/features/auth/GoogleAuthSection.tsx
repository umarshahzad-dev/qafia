import { extractApiErrorDetail } from "@qafia/api-client";
import {
	type FormEvent,
	useCallback,
	useEffect,
	useId,
	useRef,
	useState,
} from "react";
import { useNavigate } from "react-router";
import { useAuth } from "../../app/auth";
import { useApiClient, useTheme } from "../../app/providers";
import {
	ConsentCheckboxes,
	FieldError,
	FormAlert,
	INPUT_CLASS,
	LanguagePreferencesFields,
	USERNAME_PATTERN,
	mapFieldErrors,
} from "./AuthPrimitives";

interface GoogleCredentialResponse {
	credential?: string;
}

interface GoogleIdApi {
	initialize: (options: {
		client_id: string;
		callback: (response: GoogleCredentialResponse) => void;
	}) => void;
	renderButton: (
		parent: HTMLElement,
		options: {
			theme?: "outline" | "filled_black" | "filled_blue";
			size?: "large" | "medium" | "small";
			text?: "signin_with" | "signup_with" | "continue_with";
			width?: number;
		},
	) => void;
}

declare global {
	interface Window {
		google?: {
			accounts?: {
				id?: GoogleIdApi;
			};
		};
	}
}

const GSI_SCRIPT_SRC = "https://accounts.google.com/gsi/client";
let gsiLoadPromise: Promise<void> | null = null;

export function loadGsiScript(): Promise<void> {
	if (typeof window === "undefined") {
		return Promise.resolve();
	}
	if (window.google?.accounts?.id) {
		return Promise.resolve();
	}
	if (gsiLoadPromise) {
		return gsiLoadPromise;
	}
	gsiLoadPromise = new Promise((resolve, reject) => {
		const existing = document.querySelector<HTMLScriptElement>(
			`script[src="${GSI_SCRIPT_SRC}"]`,
		);
		if (existing) {
			existing.addEventListener("load", () => resolve(), { once: true });
			existing.addEventListener(
				"error",
				() => {
					gsiLoadPromise = null;
					reject(new Error("Failed to load Google Sign-In script."));
				},
				{ once: true },
			);
			return;
		}
		const script = document.createElement("script");
		script.src = GSI_SCRIPT_SRC;
		script.async = true;
		script.defer = true;
		script.onload = () => resolve();
		script.onerror = () => {
			gsiLoadPromise = null;
			reject(new Error("Failed to load Google Sign-In script."));
		};
		document.head.appendChild(script);
	});
	return gsiLoadPromise;
}

export interface GoogleAuthSectionProps {
	mode: "login" | "register";
	nextPath?: string;
	clientId?: string;
	onMockCredential?: (triggerCredential: (idToken: string) => void) => void;
}

export function GoogleAuthSection({
	mode,
	nextPath = "/",
	clientId,
	onMockCredential,
}: GoogleAuthSectionProps) {
	const resolvedClientId = (
		clientId ??
		import.meta.env.VITE_GOOGLE_CLIENT_ID ??
		""
	).trim();

	const apiClient = useApiClient();
	const navigate = useNavigate();
	const { setSession } = useAuth();
	const { resolvedTheme } = useTheme();

	const buttonContainerRef = useRef<HTMLDivElement | null>(null);
	const [pendingIdToken, setPendingIdToken] = useState<string | null>(null);
	const [submitting, setSubmitting] = useState(false);
	const [alertMessage, setAlertMessage] = useState<string | null>(null);
	const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});

	const [username, setUsername] = useState("");
	const [displayName, setDisplayName] = useState("");
	const [selectedLanguages, setSelectedLanguages] = useState<string[]>([]);
	const [primaryLanguage, setPrimaryLanguage] = useState("");
	const [ageConfirmed, setAgeConfirmed] = useState(false);
	const [termsAccepted, setTermsAccepted] = useState(false);

	const usernameId = useId();
	const displayNameId = useId();

	const handleCredential = useCallback(
		async (idToken: string) => {
			const trimmed = idToken.trim();
			if (!trimmed) {
				setAlertMessage("Google did not return an ID token. Please try again.");
				return;
			}
			setSubmitting(true);
			setAlertMessage(null);
			setFieldErrors({});
			try {
				const result = await apiClient.POST("/api/v1/auth/google", {
					body: { idToken: trimmed },
					credentials: "include",
				});
				if (result.data?.data) {
					setSession(result.data.data);
					navigate(nextPath, { replace: true });
					return;
				}
				const detail = extractApiErrorDetail(
					result.error,
					"Unable to sign in with Google.",
				);
				if (detail.code === "ONBOARDING_REQUIRED") {
					setPendingIdToken(trimmed);
					return;
				}
				if (detail.code === "EMAIL_EXISTS_UNVERIFIED") {
					setPendingIdToken(null);
					setAlertMessage(
						"An unverified password account already exists for this email. Sign in with your password and verify your email first, then connect Google.",
					);
					return;
				}
				setAlertMessage(detail.message);
			} catch (err) {
				setAlertMessage(
					extractApiErrorDetail(err, "Unable to sign in with Google.").message,
				);
			} finally {
				setSubmitting(false);
			}
		},
		[apiClient, navigate, nextPath, setSession],
	);

	const handleCredentialRef = useRef(handleCredential);
	handleCredentialRef.current = handleCredential;

	useEffect(() => {
		if (!resolvedClientId) {
			return;
		}
		if (onMockCredential) {
			onMockCredential((token: string) => {
				void handleCredentialRef.current(token);
			});
		}
	}, [resolvedClientId, onMockCredential]);

	useEffect(() => {
		if (!resolvedClientId || pendingIdToken) {
			return;
		}
		let cancelled = false;

		async function initGoogleButton() {
			if (!window.google?.accounts?.id) {
				if (onMockCredential) {
					return;
				}
				await loadGsiScript();
			}
			if (cancelled || !buttonContainerRef.current) {
				return;
			}
			const gsi = window.google?.accounts?.id;
			if (!gsi) {
				return;
			}
			buttonContainerRef.current.innerHTML = "";
			gsi.initialize({
				client_id: resolvedClientId,
				callback: (response) => {
					if (response.credential) {
						void handleCredentialRef.current(response.credential);
					}
				},
			});
			gsi.renderButton(buttonContainerRef.current, {
				theme: resolvedTheme === "dark" ? "filled_black" : "outline",
				size: "large",
				text: mode === "register" ? "signup_with" : "signin_with",
				width: 320,
			});
		}

		void initGoogleButton().catch(() => {
			if (!cancelled) {
				setAlertMessage(
					"Google Sign-In could not be loaded. Use email and password instead.",
				);
			}
		});

		return () => {
			cancelled = true;
		};
	}, [resolvedClientId, resolvedTheme, mode, pendingIdToken, onMockCredential]);

	if (!resolvedClientId) {
		return null;
	}

	async function handleOnboardingSubmit(event: FormEvent<HTMLFormElement>) {
		event.preventDefault();
		if (!pendingIdToken) {
			return;
		}

		const nextErrors: Record<string, string> = {};
		const cleanUsername = username.trim().toLowerCase();
		const cleanDisplayName = displayName.trim();

		if (!USERNAME_PATTERN.test(cleanUsername)) {
			nextErrors.username =
				"Username must be 3–30 lowercase letters, numbers, or underscores.";
		}
		if (cleanDisplayName.length > 60) {
			nextErrors.displayName = "Display name must be 60 characters or fewer.";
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
			const result = await apiClient.POST("/api/v1/auth/google", {
				body: {
					idToken: pendingIdToken,
					username: cleanUsername,
					...(cleanDisplayName.length > 0
						? { displayName: cleanDisplayName }
						: {}),
					primaryLanguage,
					selectedLanguages,
					ageConfirmed,
					termsAccepted,
				},
				credentials: "include",
			});
			if (result.data?.data) {
				setPendingIdToken(null);
				setSession(result.data.data);
				navigate(nextPath, { replace: true });
				return;
			}
			const detail = extractApiErrorDetail(
				result.error,
				"Unable to complete Google registration.",
			);
			setFieldErrors(mapFieldErrors(detail.fields));
			setAlertMessage(detail.message);
		} catch (err) {
			setAlertMessage(
				extractApiErrorDetail(err, "Unable to complete Google registration.")
					.message,
			);
		} finally {
			setSubmitting(false);
		}
	}

	return (
		<div className="space-y-4 border-t border-hairline pt-6">
			<div className="flex items-center gap-3 text-xs uppercase tracking-wider text-muted">
				<span className="h-px flex-1 bg-hairline" />
				<span>Or continue with Google</span>
				<span className="h-px flex-1 bg-hairline" />
			</div>

			{alertMessage && <FormAlert variant="error">{alertMessage}</FormAlert>}

			{pendingIdToken ? (
				<form
					onSubmit={(event) => void handleOnboardingSubmit(event)}
					noValidate
					className="space-y-4 rounded-xl border border-hairline bg-canvas p-4"
				>
					<div>
						<h2 className="font-display text-lg font-semibold text-ink">
							Finish setting up your Qafia profile
						</h2>
						<p className="mt-1 text-xs text-muted">
							Choose your handle, languages, and confirm terms to complete
							Google sign-up.
						</p>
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
							Display name (optional)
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

					<div className="flex flex-wrap items-center gap-3 pt-1">
						<button
							type="submit"
							disabled={submitting}
							className="inline-flex min-h-11 items-center justify-center rounded-lg bg-accent px-5 py-2.5 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
						>
							{submitting ? "Creating account..." : "Complete Google sign-up"}
						</button>
						<button
							type="button"
							disabled={submitting}
							onClick={() => {
								setPendingIdToken(null);
								setFieldErrors({});
								setAlertMessage(null);
							}}
							className="inline-flex min-h-11 items-center justify-center rounded-lg border border-hairline bg-surface px-4 py-2.5 text-sm font-medium text-ink transition-colors hover:border-accent"
						>
							Cancel
						</button>
					</div>
				</form>
			) : (
				<div
					ref={buttonContainerRef}
					data-testid="google-signin-button"
					aria-busy={submitting}
					className="flex min-h-11 items-center justify-center"
				/>
			)}
		</div>
	);
}
