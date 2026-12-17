import type { FeedActor, Poem } from "@qafia/api-client";
import { useState } from "react";
import { Link } from "react-router";
import {
	formatPoemDate,
	poemDirection,
	poemFontClass,
	poemTitleFontClass,
} from "../../shared/poetry";
import { ShareCardModal } from "../poem/ShareCardModal";
import { UserAvatar } from "../profile/UserAvatar";
import { PoemEngagementBar } from "../social/PoemEngagementBar";
import { getPoemExcerpt } from "./discoveryUtils";

export interface PoemCardProps {
	poem: Poem;
	repostedBy?: FeedActor | null;
}

export function PoemCard({ poem, repostedBy }: PoemCardProps) {
	const [shareOpen, setShareOpen] = useState(false);

	const dir = poemDirection(poem.language);
	const bodyFont = poemFontClass(poem.language);
	const titleFont = poemTitleFontClass(poem.language);
	const excerpt = getPoemExcerpt(poem.content);
	const dateLabel = formatPoemDate(poem.publishedAt ?? poem.createdAt);
	const tags = poem.hashtags ?? [];

	return (
		<article className="rounded-xl border border-hairline bg-surface p-5">
			{repostedBy && (
				<p className="mb-3 flex items-center gap-1.5 border-b border-hairline pb-2.5 text-xs font-medium text-muted">
					<span aria-hidden="true">↻</span>
					<span>
						Reposted by{" "}
						<Link
							to={`/u/${repostedBy.username}`}
							className="text-ink underline decoration-hairline underline-offset-2 hover:text-accent"
						>
							@{repostedBy.username}
						</Link>
					</span>
				</p>
			)}

			<div className="flex flex-wrap items-start justify-between gap-3">
				<div className="flex min-w-0 flex-1 items-center gap-3">
					<Link
						to={`/u/${poem.author.username}`}
						aria-label={`View profile for @${poem.author.username}`}
						className="shrink-0 rounded-full"
					>
						<UserAvatar
							avatarUrl={poem.author.avatarUrl}
							displayName={poem.author.displayName}
							username={poem.author.username}
							sizeClass="h-9 w-9"
							textClass="text-xs"
						/>
					</Link>
					<div className="min-w-0">
						<div className="flex flex-wrap items-baseline gap-x-1.5 gap-y-0.5">
							<Link
								to={`/u/${poem.author.username}`}
								className="truncate text-sm font-semibold text-ink hover:text-accent"
							>
								{poem.author.displayName}
							</Link>
							<Link
								to={`/u/${poem.author.username}`}
								className="truncate text-xs text-muted hover:text-ink"
							>
								@{poem.author.username}
							</Link>
						</div>
						{dateLabel && <p className="text-xs text-muted">{dateLabel}</p>}
					</div>
				</div>

				<Link
					to={`/explore/${poem.language}`}
					aria-label={`Explore ${poem.language.toUpperCase()} poems`}
					className="inline-flex min-h-8 items-center rounded-full border border-hairline bg-subtle px-2.5 py-0.5 text-xs font-medium uppercase text-muted transition-colors hover:border-accent hover:text-accent"
				>
					{poem.language}
				</Link>
			</div>

			<h3
				lang={poem.language}
				dir={dir}
				className={`bidi-plaintext ${titleFont} mt-4 text-xl font-semibold text-ink`}
			>
				<Link
					to={`/p/${poem.id}`}
					className="transition-colors hover:text-accent"
				>
					{poem.title}
				</Link>
			</h3>

			<div
				lang={poem.language}
				dir={dir}
				className={`bidi-plaintext ${bodyFont} mt-3 max-w-[65ch] whitespace-pre-wrap break-words text-base text-ink`}
			>
				{excerpt.text}
			</div>

			{tags.length > 0 && (
				<ul className="mt-4 flex flex-wrap gap-1.5" aria-label="Poem hashtags">
					{tags.map((tag) => (
						<li key={tag}>
							<Link
								to={`/explore/${poem.language}?hashtag=${encodeURIComponent(tag)}`}
								className="bidi-plaintext inline-flex min-h-8 items-center rounded-full border border-hairline bg-subtle px-2.5 py-0.5 text-xs text-muted transition-colors hover:border-accent hover:text-accent"
							>
								#{tag}
							</Link>
						</li>
					))}
				</ul>
			)}

			<div className="mt-4 space-y-3 border-t border-hairline pt-3">
				{poem.status === "published" && (
					<PoemEngagementBar poem={poem} compact />
				)}
				<div className="flex flex-wrap items-center justify-between gap-2">
					<Link
						to={`/p/${poem.id}`}
						className="inline-flex min-h-11 items-center text-xs font-medium text-accent hover:underline"
					>
						Read full poem
					</Link>
					{poem.status === "published" && (
						<button
							type="button"
							onClick={() => setShareOpen(true)}
							className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-3 py-1.5 text-xs font-medium text-ink transition-colors hover:border-accent"
						>
							Share Card
						</button>
					)}
				</div>
			</div>

			{shareOpen && (
				<ShareCardModal poem={poem} onClose={() => setShareOpen(false)} />
			)}
		</article>
	);
}
