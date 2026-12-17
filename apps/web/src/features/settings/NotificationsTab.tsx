import {
	type NotificationPreferences,
	extractApiErrorMessage,
} from "@qafia/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import { FormAlert } from "../auth/AuthPrimitives";

type PreferenceKey = keyof NotificationPreferences;

const PREFERENCE_ITEMS: readonly {
	key: PreferenceKey;
	label: string;
	description: string;
}[] = [
	{
		key: "poemLiked",
		label: "Poem likes",
		description: "Notify when another poet appreciates one of your poems.",
	},
	{
		key: "commentCreated",
		label: "Poem comments",
		description: "Notify when someone leaves a comment on your poem.",
	},
	{
		key: "commentReplied",
		label: "Comment replies",
		description: "Notify when someone replies to your comment.",
	},
	{
		key: "commentLiked",
		label: "Comment likes",
		description: "Notify when someone appreciates your comment.",
	},
	{
		key: "poemReposted",
		label: "Poem reposts",
		description: "Notify when someone shares your poem to their followers.",
	},
	{
		key: "userFollowed",
		label: "New followers",
		description: "Notify when a reader or poet starts following you.",
	},
	{
		key: "aiJobCompleted",
		label: "AI completions",
		description:
			"Notify when async literary analysis or AI draft generation finishes.",
	},
];

export function NotificationsTab() {
	const apiClient = useApiClient();
	const queryClient = useQueryClient();
	const { user } = useAuth();

	const [updatingKey, setUpdatingKey] = useState<PreferenceKey | null>(null);
	const [statusError, setStatusError] = useState<string | null>(null);
	const [statusSuccess, setStatusSuccess] = useState<string | null>(null);

	const queryKey = ["notification-preferences", user?.id ?? "guest"] as const;

	const {
		data: preferences,
		error,
		isPending,
		isError,
		isFetching,
		refetch,
	} = useQuery<NotificationPreferences, unknown>({
		queryKey,
		enabled: Boolean(user?.id),
		queryFn: async () => {
			const result = await apiClient.GET("/api/v1/notifications/preferences");
			if (result.error !== undefined) {
				throw result.error;
			}
			if (result.response && !result.response.ok) {
				throw new Error(
					`Unable to load notification preferences (HTTP ${result.response.status}).`,
				);
			}
			if (!result.data?.data) {
				throw new Error("Notification preferences payload missing.");
			}
			return result.data.data;
		},
	});

	async function handleToggle(key: PreferenceKey, label: string) {
		if (!preferences || updatingKey !== null) {
			return;
		}
		const nextValue = !preferences[key];
		setUpdatingKey(key);
		setStatusError(null);
		setStatusSuccess(null);
		try {
			const result = await apiClient.PATCH(
				"/api/v1/notifications/preferences",
				{
					body: { [key]: nextValue },
				},
			);
			if (result.error !== undefined) {
				setStatusError(
					extractApiErrorMessage(
						result.error,
						`Unable to update "${label}" preference.`,
					),
				);
				return;
			}
			if (result.response && !result.response.ok) {
				setStatusError(
					`Unable to update "${label}" preference (HTTP ${result.response.status}).`,
				);
				return;
			}
			if (result.data?.data) {
				queryClient.setQueryData(queryKey, result.data.data);
			}
			setStatusSuccess(
				`${label} notifications ${nextValue ? "enabled" : "paused"}.`,
			);
		} catch (err) {
			setStatusError(
				extractApiErrorMessage(err, `Unable to update "${label}" preference.`),
			);
		} finally {
			setUpdatingKey(null);
		}
	}

	return (
		<section className="rounded-xl border border-hairline bg-surface p-6">
			<h2 className="font-display text-xl font-semibold text-ink">
				Notifications
			</h2>
			<p className="mt-1 text-xs text-muted">
				Choose which in-app activity alerts appear in your notifications stream.
			</p>

			<div className="mt-4 space-y-3">
				{statusError && <FormAlert variant="error">{statusError}</FormAlert>}
				{statusSuccess && (
					<FormAlert variant="success">{statusSuccess}</FormAlert>
				)}
			</div>

			{isPending ? (
				<div
					aria-busy="true"
					aria-label="Loading notification preferences"
					className="mt-5 space-y-3"
				>
					<div className="h-14 animate-pulse rounded-xl border border-hairline bg-subtle" />
					<div className="h-14 animate-pulse rounded-xl border border-hairline bg-subtle" />
					<div className="h-14 animate-pulse rounded-xl border border-hairline bg-subtle" />
				</div>
			) : isError ? (
				<div
					role="alert"
					className="mt-5 rounded-xl border border-danger/30 bg-canvas p-5"
				>
					<p className="text-sm font-semibold text-danger">
						Could not load notification preferences
					</p>
					<p className="mt-1 text-xs text-muted">
						{extractApiErrorMessage(
							error,
							"Unable to load notification preferences right now.",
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
			) : !preferences ? null : (
				<ul className="mt-5 divide-y divide-hairline rounded-xl border border-hairline bg-canvas">
					{PREFERENCE_ITEMS.map((item) => {
						const enabled = Boolean(preferences[item.key]);
						const isUpdating = updatingKey === item.key;
						return (
							<li
								key={item.key}
								className="flex items-center justify-between gap-4 p-4"
							>
								<div className="min-w-0">
									<p className="text-sm font-semibold text-ink">{item.label}</p>
									<p className="mt-0.5 text-xs text-muted">
										{item.description}
									</p>
								</div>

								<button
									type="button"
									role="switch"
									aria-checked={enabled}
									aria-label={item.label}
									disabled={updatingKey !== null}
									onClick={() => void handleToggle(item.key, item.label)}
									className={[
										"inline-flex min-h-11 min-w-20 shrink-0 items-center justify-between gap-2 rounded-full border px-3 py-1.5 text-xs font-semibold transition-colors disabled:opacity-60",
										enabled
											? "border-accent bg-accent text-surface"
											: "border-hairline bg-surface text-muted hover:border-accent hover:text-ink",
									].join(" ")}
								>
									<span>{isUpdating ? "..." : enabled ? "On" : "Off"}</span>
									<span
										aria-hidden="true"
										className={[
											"h-3 w-3 rounded-full border",
											enabled
												? "border-surface bg-surface"
												: "border-muted bg-subtle",
										].join(" ")}
									/>
								</button>
							</li>
						);
					})}
				</ul>
			)}
		</section>
	);
}
