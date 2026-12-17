import type { WriterSummary } from "@qafia/api-client";
import { Link } from "react-router";
import { UserAvatar } from "../profile/UserAvatar";
import { FollowButton } from "../social/FollowButton";

export interface WriterCardProps {
	writer: WriterSummary;
	variant?: "full" | "compact";
}

export function WriterCard({ writer, variant = "full" }: WriterCardProps) {
	const isCompact = variant === "compact";
	const extraLanguages = (writer.selectedLanguages ?? []).filter(
		(code) => code.toLowerCase() !== writer.primaryLanguage.toLowerCase(),
	);

	return (
		<article
			className={[
				"rounded-xl border border-hairline bg-surface",
				isCompact ? "p-3" : "p-4",
			].join(" ")}
		>
			<div className="flex items-start justify-between gap-3">
				<div className="flex min-w-0 flex-1 items-start gap-2.5">
					<Link
						to={`/u/${writer.username}`}
						aria-label={`View profile for @${writer.username}`}
						className="shrink-0 rounded-full"
					>
						<UserAvatar
							avatarUrl={writer.avatarUrl}
							displayName={writer.displayName}
							username={writer.username}
							sizeClass={isCompact ? "h-9 w-9" : "h-10 w-10"}
							textClass="text-xs"
						/>
					</Link>

					<div className="min-w-0 flex-1">
						<div className="flex flex-wrap items-center gap-1.5">
							<Link
								to={`/u/${writer.username}`}
								className="truncate text-sm font-semibold text-ink hover:text-accent"
							>
								{writer.displayName}
							</Link>
							<span className="rounded-full border border-hairline bg-subtle px-2 py-0.5 font-mono text-[10px] uppercase text-muted">
								{writer.primaryLanguage}
							</span>
						</div>

						<p className="truncate text-xs text-muted">
							<Link to={`/u/${writer.username}`} className="hover:text-ink">
								@{writer.username}
							</Link>
						</p>

						{writer.bio && (
							<p
								className={[
									"bidi-plaintext mt-1.5 text-xs leading-relaxed text-muted",
									isCompact ? "line-clamp-1" : "line-clamp-2",
								].join(" ")}
							>
								{writer.bio}
							</p>
						)}

						<div className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted">
							<span className="tabular-nums">
								{writer.poemsCount} {writer.poemsCount === 1 ? "poem" : "poems"}
							</span>
							<span className="tabular-nums">
								{writer.followersCount}{" "}
								{writer.followersCount === 1 ? "follower" : "followers"}
							</span>
							{!isCompact && extraLanguages.length > 0 && (
								<span className="font-mono text-[11px] uppercase">
									+{extraLanguages.join(", ")}
								</span>
							)}
						</div>
					</div>
				</div>

				<div className="shrink-0">
					<FollowButton
						userId={writer.id}
						username={writer.username}
						isFollowing={writer.isFollowing}
						compact
					/>
				</div>
			</div>
		</article>
	);
}
