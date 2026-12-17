import { type PrivateUser, extractApiErrorDetail } from "@qafia/api-client";
import { useQueryClient } from "@tanstack/react-query";
import { type FormEvent, useEffect, useId, useState } from "react";
import { Link, useSearchParams } from "react-router";
import { useAuth } from "../../app/auth";
import {
	type ThemePreference,
	useApiClient,
	useTheme,
} from "../../app/providers";
import {
	FormAlert,
	LanguagePreferencesFields,
	mapFieldErrors,
} from "../auth/AuthPrimitives";
import { AccountSecurityTab } from "./AccountSecurityTab";
import { BlockedUsersTab } from "./BlockedUsersTab";
import { NotificationsTab } from "./NotificationsTab";
import { ProfileMediaTab } from "./ProfileMediaTab";

type SettingsTabKey =
	| "profile"
	| "languages"
	| "security"
	| "notifications"
	| "blocked"
	| "appearance";

const SETTINGS_TABS: readonly { key: SettingsTabKey; label: string }[] = [
	{ key: "profile", label: "Profile & Media" },
	{ key: "languages", label: "Languages" },
	{ key: "security", label: "Account & Security" },
	{ key: "notifications", label: "Notifications" },
	{ key: "blocked", label: "Blocked Users" },
	{ key: "appearance", label: "Appearance" },
];

const THEME_CHOICES: readonly {
	value: ThemePreference;
	label: string;
	description: string;
}[] = [
	{
		value: "light",
		label: "Light",
		description: "Warm parchment canvas with deep ink typography.",
	},
	{
		value: "dark",
		label: "Dark",
		description: "Low-glare charcoal ink with warm amber highlights.",
	},
	{
		value: "system",
		label: "System",
		description: "Follows your operating system light or dark setting.",
	},
];

function resolveSettingsTab(raw: string | null): SettingsTabKey {
	switch (raw) {
		case "languages":
		case "security":
		case "notifications":
		case "blocked":
		case "appearance":
			return raw;
		default:
			return "profile";
	}
}

function LanguagesSettingsTab({ user }: { user: PrivateUser }) {
	const apiClient = useApiClient();
	const queryClient = useQueryClient();
	const { updateUser } = useAuth();

	const [selectedLanguages, setSelectedLanguages] = useState<string[]>(
		() => user.selectedLanguages ?? [],
	);
	const [primaryLanguage, setPrimaryLanguage] = useState(user.primaryLanguage);
	const [submitting, setSubmitting] = useState(false);
	const [alertMessage, setAlertMessage] = useState<string | null>(null);
	const [successMessage, setSuccessMessage] = useState<string | null>(null);
	const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});

	useEffect(() => {
		setSelectedLanguages(user.selectedLanguages ?? []);
		setPrimaryLanguage(user.primaryLanguage);
	}, [user.selectedLanguages, user.primaryLanguage]);

	async function handleSubmit(event: FormEvent<HTMLFormElement>) {
		event.preventDefault();
		const nextErrors: Record<string, string> = {};

		if (selectedLanguages.length < 1 || selectedLanguages.length > 5) {
			nextErrors.selectedLanguages = "Select between 1 and 5 languages.";
		}
		if (!primaryLanguage || !selectedLanguages.includes(primaryLanguage)) {
			nextErrors.primaryLanguage =
				"Primary language must be one of your selected languages.";
		}
		if (Object.keys(nextErrors).length > 0) {
			setFieldErrors(nextErrors);
			return;
		}

		setSubmitting(true);
		setAlertMessage(null);
		setSuccessMessage(null);
		setFieldErrors({});
		try {
			const result = await apiClient.PUT("/api/v1/users/me/languages", {
				body: {
					interfaceLanguage: user.interfaceLanguage || "en",
					primaryLanguage,
					selectedLanguages,
				},
			});
			if (result.data?.data) {
				updateUser(result.data.data);
				await queryClient.invalidateQueries({
					queryKey: ["profile", result.data.data.username.toLowerCase()],
				});
				setSuccessMessage("Language preferences updated.");
				return;
			}
			const detail = extractApiErrorDetail(
				result.error,
				"Unable to update language preferences.",
			);
			setFieldErrors(mapFieldErrors(detail.fields));
			setAlertMessage(detail.message);
		} catch (err) {
			setAlertMessage(
				extractApiErrorDetail(err, "Unable to update language preferences.")
					.message,
			);
		} finally {
			setSubmitting(false);
		}
	}

	return (
		<section className="rounded-xl border border-hairline bg-surface p-6">
			<h2 className="font-display text-xl font-semibold text-ink">
				Language Preferences
			</h2>
			<p className="mt-1 text-xs text-muted">
				Choose the poetic traditions you read and compose in.
			</p>

			<div className="mt-4 rounded-lg border border-hairline bg-subtle px-3.5 py-2.5 text-xs text-ink">
				<span className="text-muted">Interface language:</span>{" "}
				<span className="font-semibold">English (MVP)</span>
			</div>

			<form
				onSubmit={(event) => void handleSubmit(event)}
				noValidate
				className="mt-5 space-y-5"
			>
				{alertMessage && <FormAlert variant="error">{alertMessage}</FormAlert>}
				{successMessage && (
					<FormAlert variant="success">{successMessage}</FormAlert>
				)}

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

				<button
					type="submit"
					disabled={submitting}
					className="inline-flex min-h-11 items-center justify-center rounded-lg bg-accent px-5 py-2.5 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
				>
					{submitting ? "Saving..." : "Save languages"}
				</button>
			</form>
		</section>
	);
}

function AppearanceSettingsTab() {
	const apiClient = useApiClient();
	const { updateUser } = useAuth();
	const { theme, setTheme } = useTheme();
	const [savingTheme, setSavingTheme] = useState<ThemePreference | null>(null);
	const [alertMessage, setAlertMessage] = useState<string | null>(null);
	const [successMessage, setSuccessMessage] = useState<string | null>(null);

	async function handleSelectTheme(nextTheme: ThemePreference) {
		const previousTheme = theme;
		setTheme(nextTheme);
		setSavingTheme(nextTheme);
		setAlertMessage(null);
		setSuccessMessage(null);
		try {
			const result = await apiClient.PATCH("/api/v1/users/me", {
				body: { theme: nextTheme },
			});
			if (result.data?.data) {
				updateUser(result.data.data);
				setSuccessMessage(`Appearance saved (${nextTheme}).`);
				return;
			}
			setTheme(previousTheme);
			setAlertMessage(
				extractApiErrorDetail(
					result.error,
					"Unable to save appearance preference.",
				).message,
			);
		} catch (err) {
			setTheme(previousTheme);
			setAlertMessage(
				extractApiErrorDetail(err, "Unable to save appearance preference.")
					.message,
			);
		} finally {
			setSavingTheme(null);
		}
	}

	return (
		<section className="rounded-xl border border-hairline bg-surface p-6">
			<h2 className="font-display text-xl font-semibold text-ink">
				Appearance
			</h2>
			<p className="mt-1 text-xs text-muted">
				Your theme preference syncs across signed-in sessions.
			</p>

			<div className="mt-4 space-y-3">
				{alertMessage && <FormAlert variant="error">{alertMessage}</FormAlert>}
				{successMessage && (
					<FormAlert variant="success">{successMessage}</FormAlert>
				)}
			</div>

			<fieldset
				aria-label="Reading theme"
				className="mt-5 grid gap-3 border-0 p-0 sm:grid-cols-3"
			>
				{THEME_CHOICES.map((choice) => {
					const active = theme === choice.value;
					return (
						<button
							key={choice.value}
							type="button"
							disabled={savingTheme !== null}
							aria-pressed={active}
							onClick={() => void handleSelectTheme(choice.value)}
							className={[
								"flex min-h-24 flex-col items-start justify-between rounded-xl border p-4 text-left transition-colors disabled:opacity-70",
								active
									? "border-accent bg-subtle"
									: "border-hairline bg-canvas hover:border-accent/60",
							].join(" ")}
						>
							<div className="flex w-full items-center justify-between gap-2">
								<span className="text-sm font-semibold text-ink">
									{choice.label}
								</span>
								{active && (
									<span className="rounded bg-surface px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wide text-accent">
										Active
									</span>
								)}
							</div>
							<p className="mt-2 text-xs leading-relaxed text-muted">
								{choice.description}
							</p>
						</button>
					);
				})}
			</fieldset>
		</section>
	);
}

export interface SettingsPageProps {
	googleClientId?: string;
	onMockDeleteGoogleCredential?: (
		triggerCredential: (idToken: string) => void,
	) => void;
}

export function SettingsPage({
	googleClientId,
	onMockDeleteGoogleCredential,
}: SettingsPageProps) {
	const { user } = useAuth();
	const [searchParams, setSearchParams] = useSearchParams();
	const tabListId = useId();
	const activeTab = resolveSettingsTab(searchParams.get("tab"));

	if (!user) {
		return null;
	}

	function handleSelectTab(tab: SettingsTabKey) {
		setSearchParams({ tab }, { replace: true });
	}

	const activeTabId = `${tabListId}-${activeTab}-tab`;
	const activePanelId = `${tabListId}-${activeTab}-panel`;

	return (
		<div className="space-y-6">
			<header className="flex flex-wrap items-end justify-between gap-4 border-b border-hairline pb-5">
				<div>
					<p className="text-xs font-semibold uppercase tracking-widest text-accent">
						Account
					</p>
					<h1 className="mt-2 font-display text-3xl font-semibold tracking-tight text-ink">
						Settings
					</h1>
					<p className="mt-1 text-sm text-muted">
						Manage your poet profile, languages, security, and reading theme.
					</p>
				</div>
				<Link
					to={`/u/${user.username}`}
					className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-4 py-2 text-xs font-medium text-ink transition-colors hover:border-accent"
				>
					View public profile
				</Link>
			</header>

			<div
				role="tablist"
				aria-label="Settings sections"
				className="flex flex-wrap gap-2 border-b border-hairline pb-3"
			>
				{SETTINGS_TABS.map((tab) => {
					const selected = activeTab === tab.key;
					const tabId = `${tabListId}-${tab.key}-tab`;
					const panelId = `${tabListId}-${tab.key}-panel`;
					return (
						<button
							key={tab.key}
							id={tabId}
							type="button"
							role="tab"
							aria-selected={selected}
							aria-controls={panelId}
							onClick={() => handleSelectTab(tab.key)}
							className={[
								"min-h-11 rounded-lg border px-4 py-2 text-sm font-medium transition-colors",
								selected
									? "border-accent bg-subtle text-accent"
									: "border-hairline bg-surface text-muted hover:text-ink",
							].join(" ")}
						>
							{tab.label}
						</button>
					);
				})}
			</div>

			<div id={activePanelId} role="tabpanel" aria-labelledby={activeTabId}>
				{activeTab === "profile" && <ProfileMediaTab user={user} />}
				{activeTab === "languages" && <LanguagesSettingsTab user={user} />}
				{activeTab === "security" && (
					<AccountSecurityTab
						user={user}
						googleClientId={googleClientId}
						onMockDeleteGoogleCredential={onMockDeleteGoogleCredential}
					/>
				)}
				{activeTab === "notifications" && <NotificationsTab />}
				{activeTab === "blocked" && <BlockedUsersTab />}
				{activeTab === "appearance" && <AppearanceSettingsTab />}
			</div>
		</div>
	);
}
