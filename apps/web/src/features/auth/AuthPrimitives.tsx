import { type Language, extractApiErrorMessage } from "@qafia/api-client";
import { useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { useEffect, useId, useRef } from "react";
import { Link } from "react-router";
import { useApiClient } from "../../app/providers";

export const USERNAME_PATTERN = /^[a-z0-9_]{3,30}$/;

const FIELD_KEY_ALIASES: Record<string, string> = {
	display_name: "displayName",
	primary_language: "primaryLanguage",
	selected_languages: "selectedLanguages",
	age_confirmed: "ageConfirmed",
	terms_accepted: "termsAccepted",
	current_password: "currentPassword",
	new_password: "newPassword",
};

export function mapFieldErrors(
	fields?: Record<string, string[]>,
): Record<string, string> {
	if (!fields) {
		return {};
	}
	const mapped: Record<string, string> = {};
	for (const [rawKey, messages] of Object.entries(fields)) {
		const first = messages[0]?.trim();
		if (first) {
			const normalizedKey = FIELD_KEY_ALIASES[rawKey] ?? rawKey;
			mapped[normalizedKey] = first;
		}
	}
	return mapped;
}

export function safeNextPath(raw: string | null): string {
	if (!raw) {
		return "/";
	}
	if (
		!raw.startsWith("/") ||
		raw.startsWith("//") ||
		raw.startsWith("/\\") ||
		raw.includes("\r") ||
		raw.includes("\n")
	) {
		return "/";
	}
	return raw;
}

export function useLanguagesQuery() {
	const apiClient = useApiClient();
	return useQuery<Language[], unknown>({
		queryKey: ["languages"],
		queryFn: async () => {
			const result = await apiClient.GET("/api/v1/languages");
			if (result.error !== undefined) {
				throw result.error;
			}
			if (result.response && !result.response.ok) {
				throw new Error(
					`Unable to load languages (HTTP ${result.response.status}).`,
				);
			}
			return result.data?.data ?? [];
		},
	});
}

export function AuthCard({
	eyebrow,
	title,
	subtitle,
	headingId,
	children,
}: {
	eyebrow: string;
	title: string;
	subtitle: string;
	headingId: string;
	children: ReactNode;
}) {
	return (
		<section
			aria-labelledby={headingId}
			className="mx-auto w-full max-w-[520px] rounded-xl border border-hairline bg-surface p-6 sm:p-8"
		>
			<header className="border-b border-hairline pb-5">
				<p className="text-xs font-semibold uppercase tracking-widest text-accent">
					{eyebrow}
				</p>
				<h1
					id={headingId}
					className="mt-2 font-display text-3xl font-semibold tracking-tight text-ink"
				>
					{title}
				</h1>
				<p className="mt-2 text-sm leading-relaxed text-muted">{subtitle}</p>
			</header>
			<div className="mt-6 space-y-6">{children}</div>
		</section>
	);
}

export function FormAlert({
	variant,
	children,
}: {
	variant: "error" | "success" | "warning";
	children: ReactNode;
}) {
	if (variant === "error") {
		return (
			<div
				role="alert"
				className="rounded-xl border border-danger/30 bg-surface p-4 text-sm leading-relaxed text-danger"
			>
				{children}
			</div>
		);
	}
	const variantClass =
		variant === "success"
			? "border-success/30 text-success"
			: "border-warning/30 text-warning";

	return (
		<output
			className={`block rounded-xl border bg-surface p-4 text-sm leading-relaxed ${variantClass}`}
		>
			{children}
		</output>
	);
}

export function FieldError({
	id,
	message,
}: {
	id: string;
	message?: string;
}) {
	if (!message) {
		return null;
	}
	return (
		<p id={id} role="alert" className="mt-1.5 text-xs font-medium text-danger">
			{message}
		</p>
	);
}

export const INPUT_CLASS =
	"w-full rounded-lg border border-hairline bg-subtle px-3.5 py-2.5 text-sm text-ink placeholder:text-muted focus:border-accent";

export interface LanguagePreferencesFieldsProps {
	selectedLanguages: string[];
	primaryLanguage: string;
	onChange: (nextSelected: string[], nextPrimary: string) => void;
	selectedError?: string;
	primaryError?: string;
}

export function LanguagePreferencesFields({
	selectedLanguages,
	primaryLanguage,
	onChange,
	selectedError,
	primaryError,
}: LanguagePreferencesFieldsProps) {
	const groupId = useId();
	const primaryId = useId();
	const selectedErrorId = `${groupId}-selected-error`;
	const primaryErrorId = `${primaryId}-primary-error`;
	const initializedRef = useRef(false);

	const { data, error, isPending, isError, isFetching, refetch } =
		useLanguagesQuery();
	const languages = data ?? [];

	useEffect(() => {
		if (
			initializedRef.current ||
			languages.length === 0 ||
			selectedLanguages.length > 0
		) {
			return;
		}
		initializedRef.current = true;
		const preferred =
			languages.find((lang) => lang.code === "en")?.code ??
			languages[0]?.code ??
			"";
		if (preferred) {
			onChange([preferred], preferred);
		}
	}, [languages, selectedLanguages.length, onChange]);

	function handleToggleLanguage(code: string, checked: boolean) {
		initializedRef.current = true;
		if (checked) {
			if (selectedLanguages.includes(code) || selectedLanguages.length >= 5) {
				return;
			}
			const nextSelected = [...selectedLanguages, code];
			const nextPrimary =
				primaryLanguage && nextSelected.includes(primaryLanguage)
					? primaryLanguage
					: code;
			onChange(nextSelected, nextPrimary);
			return;
		}

		const nextSelected = selectedLanguages.filter((item) => item !== code);
		const nextPrimary = nextSelected.includes(primaryLanguage)
			? primaryLanguage
			: (nextSelected[0] ?? "");
		onChange(nextSelected, nextPrimary);
	}

	const selectedLanguageItems = languages.filter((lang) =>
		selectedLanguages.includes(lang.code),
	);

	return (
		<div className="space-y-4">
			<fieldset
				aria-describedby={selectedError ? selectedErrorId : undefined}
				className="space-y-2 border-0 p-0"
			>
				<legend className="text-sm font-medium text-ink">
					Reading &amp; writing languages (1–5)
				</legend>
				<p className="text-xs text-muted">
					Used to tailor your feed and poetry discovery.
				</p>

				{isPending ? (
					<div
						aria-busy="true"
						aria-label="Loading language choices"
						className="grid grid-cols-2 gap-2 pt-1"
					>
						{["l1", "l2", "l3", "l4"].map((key) => (
							<div
								key={key}
								className="h-11 animate-pulse rounded-lg bg-subtle"
							/>
						))}
					</div>
				) : isError ? (
					<div
						role="alert"
						className="rounded-lg border border-danger/30 bg-surface p-3 text-xs text-danger"
					>
						<p>
							{extractApiErrorMessage(
								error,
								"Unable to load languages. Please retry.",
							)}
						</p>
						<button
							type="button"
							onClick={() => void refetch()}
							disabled={isFetching}
							className="mt-2 inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-3 py-1.5 font-medium text-ink hover:border-accent disabled:opacity-60"
						>
							{isFetching ? "Retrying..." : "Retry"}
						</button>
					</div>
				) : languages.length === 0 ? (
					<div className="rounded-lg border border-hairline bg-subtle p-3 text-xs text-muted">
						<p>No active languages available right now.</p>
						<button
							type="button"
							onClick={() => void refetch()}
							disabled={isFetching}
							className="mt-2 inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-3 py-1.5 font-medium text-ink hover:border-accent disabled:opacity-60"
						>
							{isFetching ? "Refreshing..." : "Refresh"}
						</button>
					</div>
				) : (
					<div className="grid grid-cols-1 gap-2 pt-1 sm:grid-cols-2">
						{languages.map((lang) => {
							const checked = selectedLanguages.includes(lang.code);
							const disabled = !checked && selectedLanguages.length >= 5;
							const checkboxId = `${groupId}-${lang.code}`;
							return (
								<label
									key={lang.code}
									htmlFor={checkboxId}
									className={[
										"flex min-h-11 cursor-pointer items-center justify-between gap-2 rounded-lg border px-3 py-2 text-sm transition-colors",
										checked
											? "border-accent bg-subtle text-ink"
											: "border-hairline bg-surface text-muted hover:border-accent/60",
										disabled ? "cursor-not-allowed opacity-50" : "",
									].join(" ")}
								>
									<span className="flex items-center gap-2">
										<input
											id={checkboxId}
											type="checkbox"
											checked={checked}
											disabled={disabled}
											onChange={(event) =>
												handleToggleLanguage(lang.code, event.target.checked)
											}
											className="h-4 w-4 accent-accent"
										/>
										<span className="font-medium text-ink">{lang.name}</span>
									</span>
									<span
										lang={lang.code}
										dir={lang.direction}
										className="bidi-plaintext text-sm text-muted"
									>
										{lang.nativeName}
									</span>
								</label>
							);
						})}
					</div>
				)}

				<FieldError id={selectedErrorId} message={selectedError} />
			</fieldset>

			<div>
				<label
					htmlFor={primaryId}
					className="block text-sm font-medium text-ink"
				>
					Primary language
				</label>
				<select
					id={primaryId}
					value={primaryLanguage}
					disabled={selectedLanguageItems.length === 0}
					aria-invalid={Boolean(primaryError)}
					aria-describedby={primaryError ? primaryErrorId : undefined}
					onChange={(event) => onChange(selectedLanguages, event.target.value)}
					className={`mt-1.5 min-h-11 ${INPUT_CLASS}`}
				>
					{selectedLanguageItems.length === 0 ? (
						<option value="">Select at least one language above</option>
					) : (
						selectedLanguageItems.map((lang) => (
							<option key={lang.code} value={lang.code}>
								{lang.name} ({lang.nativeName})
							</option>
						))
					)}
				</select>
				<FieldError id={primaryErrorId} message={primaryError} />
			</div>
		</div>
	);
}

export function ConsentCheckboxes({
	ageConfirmed,
	termsAccepted,
	onAgeChange,
	onTermsChange,
	ageError,
	termsError,
}: {
	ageConfirmed: boolean;
	termsAccepted: boolean;
	onAgeChange: (checked: boolean) => void;
	onTermsChange: (checked: boolean) => void;
	ageError?: string;
	termsError?: string;
}) {
	const ageId = useId();
	const termsId = useId();
	const ageErrorId = `${ageId}-error`;
	const termsErrorId = `${termsId}-error`;

	return (
		<div className="space-y-3 pt-1">
			<div>
				<label
					htmlFor={ageId}
					className="flex min-h-11 cursor-pointer items-start gap-2.5 text-sm text-ink"
				>
					<input
						id={ageId}
						type="checkbox"
						checked={ageConfirmed}
						aria-invalid={Boolean(ageError)}
						aria-describedby={ageError ? ageErrorId : undefined}
						onChange={(event) => onAgeChange(event.target.checked)}
						className="mt-1 h-4 w-4 shrink-0 accent-accent"
					/>
					<span>I confirm I am at least 13 years old.</span>
				</label>
				<FieldError id={ageErrorId} message={ageError} />
			</div>

			<div>
				<label
					htmlFor={termsId}
					className="flex min-h-11 cursor-pointer items-start gap-2.5 text-sm text-ink"
				>
					<input
						id={termsId}
						type="checkbox"
						checked={termsAccepted}
						aria-invalid={Boolean(termsError)}
						aria-describedby={termsError ? termsErrorId : undefined}
						onChange={(event) => onTermsChange(event.target.checked)}
						className="mt-1 h-4 w-4 shrink-0 accent-accent"
					/>
					<span>
						I accept the{" "}
						<Link
							to="/terms"
							className="font-medium text-accent underline underline-offset-4 hover:opacity-80"
						>
							Terms of Service
						</Link>{" "}
						and{" "}
						<Link
							to="/privacy"
							className="font-medium text-accent underline underline-offset-4 hover:opacity-80"
						>
							Privacy Policy
						</Link>
						.
					</span>
				</label>
				<FieldError id={termsErrorId} message={termsError} />
			</div>
		</div>
	);
}
