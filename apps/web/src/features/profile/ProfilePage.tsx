import {
	type Language,
	type PublicProfile,
	extractApiErrorDetail,
	extractApiErrorMessage,
} from "@qafia/api-client";
import { useQuery } from "@tanstack/react-query";
import { useId, useMemo, useState } from "react";
import { Link, useParams } from "react-router";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import { poemDirection } from "../../shared/poetry";
import { FormAlert, useLanguagesQuery } from "../auth/AuthPrimitives";
import { ProfileCollectionsTab } from "../collections/ProfileCollectionsTab";
import { BlockUserModal } from "../social/BlockUserModal";
import { FollowButton } from "../social/FollowButton";
import {
	FollowListModal,
	type FollowListMode,
} from "../social/FollowListModal";
import { ReportModal } from "../social/ReportModal";
import {
	SocialGateNotice,
	type SocialGateReason,
	checkVerifiedActionGate,
} from "../social/socialUtils";
import { ProfilePoemsTab } from "./ProfilePoemsTab";
import { UserAvatar } from "./UserAvatar";

type ProfileTab = "poems" | "collections";

class ProfileNotFoundError extends Error {
	constructor() {
		super("Poet not found.");
		this.name = "ProfileNotFoundError";
	}
}

function formatJoinedMonthYear(iso: string): string {
	const parsed = new Date(iso);
	if (Number.isNaN(parsed.getTime())) {
		return "";
	}
	return new Intl.DateTimeFormat("en-US", {
		month: "long",
		year: "numeric",
	}).format(parsed);
}

export function ProfilePage() {
	const { username = "" } = useParams<{ username: string }>();
	const normalizedUsername = username.trim().toLowerCase();
	const apiClient = useApiClient();
	const { status, user } = useAuth();
	const { data: languages } = useLanguagesQuery();
	const [activeTab, setActiveTab] = useState<ProfileTab>("poems");
	const [followListMode, setFollowListMode] = useState<FollowListMode | null>(
		null,
	);
	const [showBlockModal, setShowBlockModal] = useState(false);
	const [showReportModal, setShowReportModal] = useState(false);
	const [safetyGate, setSafetyGate] = useState<{
		reason: SocialGateReason;
		actionLabel: string;
	} | null>(null);
	const [blockedTarget, setBlockedTarget] = useState<{
		username: string;
		displayName: string;
	} | null>(null);
	const [trackedUsername, setTrackedUsername] = useState(normalizedUsername);
	const tabsId = useId();

	if (trackedUsername !== normalizedUsername) {
		setTrackedUsername(normalizedUsername);
		setFollowListMode(null);
		setShowBlockModal(false);
		setShowReportModal(false);
		setSafetyGate(null);
		setBlockedTarget(null);
	}

	const languagesByCode = useMemo(() => {
		const map = new Map<string, Language>();
		for (const lang of languages ?? []) {
			map.set(lang.code, lang);
		}
		return map;
	}, [languages]);

	const {
		data: profile,
		error,
		isPending,
		isError,
		isFetching,
		refetch,
	} = useQuery<PublicProfile, unknown>({
		queryKey: ["profile", normalizedUsername, user?.id ?? "guest"],
		enabled: normalizedUsername.length > 0,
		queryFn: async () => {
			const result = await apiClient.GET("/api/v1/users/{username}", {
				params: { path: { username: normalizedUsername } },
			});
			if (result.response?.status === 404) {
				throw new ProfileNotFoundError();
			}
			if (result.error !== undefined) {
				const detail = extractApiErrorDetail(result.error);
				if (detail.code === "NOT_FOUND") {
					throw new ProfileNotFoundError();
				}
				throw result.error;
			}
			if (result.response && !result.response.ok) {
				throw new Error(
					`Unable to load profile (HTTP ${result.response.status}).`,
				);
			}
			if (!result.data?.data) {
				throw new Error("Profile payload missing.");
			}
			return result.data.data;
		},
	});

	if (blockedTarget) {
		return (
			<section className="space-y-4 rounded-xl border border-hairline bg-surface p-6 sm:p-8">
				<h1 className="font-display text-2xl font-semibold text-ink">
					Account blocked
				</h1>
				<FormAlert variant="success">
					You blocked {blockedTarget.displayName} (@{blockedTarget.username}).
					Their profile, poems, chapbooks, and comments are now hidden from you.
				</FormAlert>
				<div className="flex flex-wrap gap-2">
					<Link
						to="/settings?tab=blocked"
						className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-sm font-medium text-ink transition-colors hover:border-accent"
					>
						Manage Blocked Users
					</Link>
					<Link
						to="/"
						className="inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90"
					>
						Back to Home
					</Link>
				</div>
				{showBlockModal && profile && (
					<BlockUserModal
						userId={profile.id}
						username={profile.username}
						displayName={profile.displayName}
						onClose={() => setShowBlockModal(false)}
					/>
				)}
			</section>
		);
	}

	if (!normalizedUsername) {
		return (
			<section className="rounded-xl border border-hairline bg-surface p-6 sm:p-8">
				<h1 className="font-display text-2xl font-semibold text-ink">
					Poet not found
				</h1>
				<p className="mt-2 text-sm text-muted">
					No poet handle was provided in this address.
				</p>
				<Link
					to="/"
					className="mt-4 inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90"
				>
					Back to Home
				</Link>
			</section>
		);
	}

	if (isPending) {
		return (
			<section
				aria-busy="true"
				aria-label="Loading poet profile"
				className="overflow-hidden rounded-xl border border-hairline bg-surface"
			>
				<div className="h-36 w-full animate-pulse bg-subtle sm:h-44" />
				<div className="space-y-5 p-6">
					<div className="-mt-14 flex items-end justify-between gap-4">
						<div className="h-24 w-24 animate-pulse rounded-full border-4 border-surface bg-subtle" />
						<div className="h-10 w-28 animate-pulse rounded-lg bg-subtle" />
					</div>
					<div className="space-y-2">
						<div className="h-7 w-48 animate-pulse rounded bg-subtle" />
						<div className="h-4 w-32 animate-pulse rounded bg-subtle" />
					</div>
					<div className="h-16 w-full animate-pulse rounded-lg bg-subtle" />
					<div className="flex gap-2">
						<div className="h-7 w-24 animate-pulse rounded-full bg-subtle" />
						<div className="h-7 w-24 animate-pulse rounded-full bg-subtle" />
					</div>
				</div>
			</section>
		);
	}

	if (isError) {
		if (error instanceof ProfileNotFoundError) {
			return (
				<section className="rounded-xl border border-hairline bg-surface p-6 sm:p-8">
					<p className="text-xs font-semibold uppercase tracking-widest text-accent">
						404
					</p>
					<h1 className="mt-2 font-display text-2xl font-semibold text-ink">
						Poet not found
					</h1>
					<p className="mt-2 text-sm text-muted">
						No active Qafia profile exists for{" "}
						<span className="font-medium text-ink">@{normalizedUsername}</span>.
					</p>
					<Link
						to="/"
						className="mt-5 inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90"
					>
						Back to Home
					</Link>
				</section>
			);
		}

		return (
			<section
				role="alert"
				className="rounded-xl border border-danger/30 bg-surface p-6"
			>
				<h1 className="text-base font-semibold text-danger">
					Could not load poet profile
				</h1>
				<p className="mt-1.5 text-sm text-muted">
					{extractApiErrorMessage(
						error,
						"Unable to load this profile right now. Please try again.",
					)}
				</p>
				<button
					type="button"
					onClick={() => void refetch()}
					disabled={isFetching}
					className="mt-4 inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
				>
					{isFetching ? "Retrying..." : "Retry"}
				</button>
			</section>
		);
	}

	if (!profile) {
		return null;
	}

	const isOwner =
		status === "authenticated" &&
		user?.username.toLowerCase() === profile.username.toLowerCase();
	const joinedLabel = formatJoinedMonthYear(profile.createdAt);
	const influences = profile.influences ?? [];
	const selectedLanguages = profile.selectedLanguages ?? [];
	const poemsTabId = `${tabsId}-poems-tab`;
	const collectionsTabId = `${tabsId}-collections-tab`;
	const poemsPanelId = `${tabsId}-poems-panel`;
	const collectionsPanelId = `${tabsId}-collections-panel`;

	return (
		<div className="space-y-6">
			<article className="overflow-hidden rounded-xl border border-hairline bg-surface">
				{profile.coverUrl ? (
					<img
						src={profile.coverUrl}
						alt={`${profile.displayName} cover`}
						className="h-40 w-full border-b border-hairline bg-subtle object-cover sm:h-48"
					/>
				) : (
					<div
						aria-hidden="true"
						className="h-32 w-full border-b border-hairline bg-subtle sm:h-40"
					/>
				)}

				<div className="p-6">
					<div className="-mt-16 flex flex-wrap items-end justify-between gap-4 sm:-mt-18">
						<div className="rounded-full bg-surface p-1">
							<UserAvatar
								avatarUrl={profile.avatarUrl}
								displayName={profile.displayName}
								username={profile.username}
								sizeClass="h-20 w-20 sm:h-24 sm:w-24"
								textClass="text-2xl"
							/>
						</div>

						{isOwner ? (
							<Link
								to="/settings"
								className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-sm font-medium text-ink transition-colors hover:border-accent"
							>
								Edit profile
							</Link>
						) : (
							<div className="flex flex-wrap items-start gap-2">
								<FollowButton
									userId={profile.id}
									username={profile.username}
									isFollowing={profile.isFollowing}
								/>
								<button
									type="button"
									onClick={() => {
										const gate = checkVerifiedActionGate(status, user, true);
										if (gate) {
											setSafetyGate({
												reason: gate,
												actionLabel: `block @${profile.username}`,
											});
											return;
										}
										setSafetyGate(null);
										setShowBlockModal(true);
									}}
									className="inline-flex min-h-11 items-center rounded-lg border border-danger/30 bg-surface px-3.5 py-2 text-sm font-medium text-danger transition-colors hover:border-danger"
								>
									Block
								</button>
								<button
									type="button"
									onClick={() => {
										const gate = checkVerifiedActionGate(status, user, false);
										if (gate) {
											setSafetyGate({
												reason: gate,
												actionLabel: `report @${profile.username}`,
											});
											return;
										}
										setSafetyGate(null);
										setShowReportModal(true);
									}}
									className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-3.5 py-2 text-sm font-medium text-muted transition-colors hover:border-accent hover:text-ink"
								>
									Report
								</button>
							</div>
						)}
					</div>

					{safetyGate && (
						<div className="mt-4">
							<SocialGateNotice
								reason={safetyGate.reason}
								actionLabel={safetyGate.actionLabel}
								onDismiss={() => setSafetyGate(null)}
							/>
						</div>
					)}

					<header className="mt-4">
						<h1 className="bidi-plaintext font-display text-2xl font-semibold tracking-tight text-ink sm:text-3xl">
							{profile.displayName}
						</h1>
						<p className="mt-0.5 text-sm text-muted">@{profile.username}</p>
					</header>

					{profile.bio && (
						<p className="bidi-plaintext mt-4 whitespace-pre-wrap break-words text-sm leading-relaxed text-ink">
							{profile.bio}
						</p>
					)}

					<div className="mt-4 flex flex-wrap items-center gap-x-5 gap-y-2 text-xs text-muted">
						{profile.location && (
							<span>
								Location:{" "}
								<span className="bidi-plaintext font-medium text-ink">
									{profile.location}
								</span>
							</span>
						)}
						{joinedLabel && <span>Joined {joinedLabel}</span>}
					</div>

					<dl className="mt-5 flex flex-wrap items-center gap-6 border-y border-hairline py-3.5 text-sm">
						<div className="flex items-baseline gap-1.5">
							<dt className="text-xs text-muted">Poems</dt>
							<dd className="font-semibold text-ink">{profile.poemsCount}</dd>
						</div>
						<div className="flex items-baseline gap-1.5">
							<dt className="sr-only">Followers</dt>
							<dd>
								<button
									type="button"
									onClick={() => setFollowListMode("followers")}
									className="inline-flex min-h-11 items-baseline gap-1.5 rounded-lg px-2 py-1 text-left transition-colors hover:bg-subtle hover:text-accent"
								>
									<span className="font-semibold tabular-nums text-ink">
										{profile.followersCount}
									</span>
									<span className="text-xs text-muted">Followers</span>
								</button>
							</dd>
						</div>
						<div className="flex items-baseline gap-1.5">
							<dt className="sr-only">Following</dt>
							<dd>
								<button
									type="button"
									onClick={() => setFollowListMode("following")}
									className="inline-flex min-h-11 items-baseline gap-1.5 rounded-lg px-2 py-1 text-left transition-colors hover:bg-subtle hover:text-accent"
								>
									<span className="font-semibold tabular-nums text-ink">
										{profile.followingCount}
									</span>
									<span className="text-xs text-muted">Following</span>
								</button>
							</dd>
						</div>
					</dl>

					{selectedLanguages.length > 0 && (
						<div className="mt-5">
							<h2 className="text-xs font-semibold uppercase tracking-wider text-muted">
								Languages
							</h2>
							<ul className="mt-2 flex flex-wrap gap-2">
								{selectedLanguages.map((code) => {
									const lang = languagesByCode.get(code);
									const isPrimary = code === profile.primaryLanguage;
									return (
										<li
											key={code}
											className={[
												"inline-flex items-center gap-1.5 rounded-full border px-3 py-1 text-xs",
												isPrimary
													? "border-accent bg-subtle text-ink"
													: "border-hairline bg-canvas text-ink",
											].join(" ")}
										>
											<span
												lang={code}
												dir={lang?.direction ?? poemDirection(code)}
												className="bidi-plaintext font-medium"
											>
												{lang ? `${lang.name} (${lang.nativeName})` : code}
											</span>
											{isPrimary && (
												<span className="rounded bg-surface px-1.5 py-0.5 text-[10px] font-semibold uppercase tracking-wide text-accent">
													Primary
												</span>
											)}
										</li>
									);
								})}
							</ul>
						</div>
					)}

					{influences.length > 0 && (
						<div className="mt-5">
							<h2 className="text-xs font-semibold uppercase tracking-wider text-muted">
								Literary influences
							</h2>
							<ul className="mt-2 flex flex-wrap gap-2">
								{influences.map((influence) => (
									<li
										key={influence}
										className="bidi-plaintext rounded-full border border-hairline bg-subtle px-3 py-1 text-xs text-ink"
									>
										{influence}
									</li>
								))}
							</ul>
						</div>
					)}
				</div>
			</article>

			<section className="rounded-xl border border-hairline bg-surface">
				<div
					role="tablist"
					aria-label="Profile sections"
					className="flex border-b border-hairline px-4"
				>
					<button
						id={poemsTabId}
						type="button"
						role="tab"
						aria-selected={activeTab === "poems"}
						aria-controls={poemsPanelId}
						onClick={() => setActiveTab("poems")}
						className={[
							"min-h-11 border-b-2 px-4 py-2.5 text-sm font-medium transition-colors",
							activeTab === "poems"
								? "border-accent text-accent"
								: "border-transparent text-muted hover:text-ink",
						].join(" ")}
					>
						Poems
					</button>
					<button
						id={collectionsTabId}
						type="button"
						role="tab"
						aria-selected={activeTab === "collections"}
						aria-controls={collectionsPanelId}
						onClick={() => setActiveTab("collections")}
						className={[
							"min-h-11 border-b-2 px-4 py-2.5 text-sm font-medium transition-colors",
							activeTab === "collections"
								? "border-accent text-accent"
								: "border-transparent text-muted hover:text-ink",
						].join(" ")}
					>
						Collections
					</button>
				</div>

				{activeTab === "poems" ? (
					<div
						id={poemsPanelId}
						role="tabpanel"
						aria-labelledby={poemsTabId}
						className="p-6"
					>
						<ProfilePoemsTab username={profile.username} isOwner={isOwner} />
					</div>
				) : (
					<div
						id={collectionsPanelId}
						role="tabpanel"
						aria-labelledby={collectionsTabId}
						className="p-6"
					>
						<ProfileCollectionsTab
							username={profile.username}
							isOwner={isOwner}
						/>
					</div>
				)}
			</section>

			{followListMode && (
				<FollowListModal
					username={profile.username}
					displayName={profile.displayName}
					mode={followListMode}
					onClose={() => setFollowListMode(null)}
				/>
			)}

			{!isOwner && showBlockModal && (
				<BlockUserModal
					userId={profile.id}
					username={profile.username}
					displayName={profile.displayName}
					onBlocked={() => {
						setShowBlockModal(false);
						setBlockedTarget({
							username: profile.username,
							displayName: profile.displayName,
						});
					}}
					onClose={() => setShowBlockModal(false)}
				/>
			)}

			{!isOwner && showReportModal && (
				<ReportModal
					targetType="user"
					targetId={profile.id}
					targetLabel={`@${profile.username}`}
					onClose={() => setShowReportModal(false)}
				/>
			)}
		</div>
	);
}
