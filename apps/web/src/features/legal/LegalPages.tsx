import { Link } from "react-router";

export function TermsPage() {
	return (
		<article aria-labelledby="terms-heading" className="space-y-6">
			<header className="border-b border-hairline pb-5">
				<p className="text-xs font-semibold uppercase tracking-widest text-accent">
					Legal
				</p>
				<h1
					id="terms-heading"
					className="mt-2 font-display text-3xl font-semibold tracking-tight text-ink"
				>
					Terms of Service
				</h1>
				<p className="mt-2 text-sm text-muted">
					Effective rules for reading, publishing, and interacting on Qafia.
				</p>
			</header>

			<div className="space-y-5 rounded-xl border border-hairline bg-surface p-6 text-sm leading-relaxed text-ink">
				<section className="space-y-1.5">
					<h2 className="font-display text-lg font-semibold">
						1. Poet Copyright Retention
					</h2>
					<p className="text-muted">
						You retain full copyright and moral rights over every poem,
						collection, and comment you write on Qafia. By publishing content,
						you grant Qafia a non-exclusive, revocable license solely to host,
						format, index for discovery, and display your work on the platform.
					</p>
				</section>

				<section className="space-y-1.5">
					<h2 className="font-display text-lg font-semibold">
						2. Minimum Age &amp; Eligibility (13+)
					</h2>
					<p className="text-muted">
						You must be at least 13 years old (or the minimum digital consent
						age in your jurisdiction) to register an account or publish content
						on Qafia.
					</p>
				</section>

				<section className="space-y-1.5">
					<h2 className="font-display text-lg font-semibold">
						3. Content Moderation &amp; Community Conduct
					</h2>
					<p className="text-muted">
						Harassment, hate speech, impersonation, spam, and unlawful content
						are prohibited. Moderators may hide reported poems or comments and
						suspend accounts that violate these standards, with actions logged
						for auditability.
					</p>
				</section>

				<section className="space-y-1.5">
					<h2 className="font-display text-lg font-semibold">
						4. Gemini AI Processing Disclosure
					</h2>
					<p className="text-muted">
						Optional AI literary analysis and draft assistance features send the
						text you explicitly submit to Google Gemini through Qafia&apos;s
						server-side background workers. Deterministic prosody and rhyme
						checks run locally without external AI calls.
					</p>
				</section>
			</div>

			<div>
				<Link
					to="/"
					className="inline-flex min-h-11 items-center text-sm font-medium text-accent underline underline-offset-4 hover:opacity-80"
				>
					Back to Home
				</Link>
			</div>
		</article>
	);
}

export function PrivacyPage() {
	return (
		<article aria-labelledby="privacy-heading" className="space-y-6">
			<header className="border-b border-hairline pb-5">
				<p className="text-xs font-semibold uppercase tracking-widest text-accent">
					Legal
				</p>
				<h1
					id="privacy-heading"
					className="mt-2 font-display text-3xl font-semibold tracking-tight text-ink"
				>
					Privacy Policy
				</h1>
				<p className="mt-2 text-sm text-muted">
					How Qafia collects, protects, and lets you remove your personal data.
				</p>
			</header>

			<div className="space-y-5 rounded-xl border border-hairline bg-surface p-6 text-sm leading-relaxed text-ink">
				<section className="space-y-1.5">
					<h2 className="font-display text-lg font-semibold">
						1. Data We Collect
					</h2>
					<p className="text-muted">
						We store account details you provide (email address, username,
						display name, language preferences, and optional profile media),
						poems and collections you create, social interactions, and minimal
						security logs (such as request IDs and abuse-prevention rate
						limits).
					</p>
				</section>

				<section className="space-y-1.5">
					<h2 className="font-display text-lg font-semibold">
						2. HttpOnly Auth Cookies &amp; Browser Storage
					</h2>
					<p className="text-muted">
						Session refresh tokens are stored strictly in rotating{" "}
						<code className="rounded bg-subtle px-1 py-0.5 font-mono text-xs text-ink">
							HttpOnly
						</code>{" "}
						cookies, and short-lived access tokens stay in JavaScript memory
						only—never in{" "}
						<code className="rounded bg-subtle px-1 py-0.5 font-mono text-xs text-ink">
							localStorage
						</code>{" "}
						or{" "}
						<code className="rounded bg-subtle px-1 py-0.5 font-mono text-xs text-ink">
							sessionStorage
						</code>
						. Only your appearance preference (
						<code className="rounded bg-subtle px-1 py-0.5 font-mono text-xs text-ink">
							qafia:theme
						</code>
						) is persisted in local browser storage.
					</p>
				</section>

				<section className="space-y-1.5">
					<h2 className="font-display text-lg font-semibold">
						3. Gemini AI Data Disclosure
					</h2>
					<p className="text-muted">
						When you request an AI literary analysis or draft generation, the
						relevant poem text or prompt is transmitted server-side to Google
						Gemini. Qafia does not expose your private email or authentication
						credentials to AI providers.
					</p>
				</section>

				<section className="space-y-1.5">
					<h2 className="font-display text-lg font-semibold">
						4. Account Deletion Rights
					</h2>
					<p className="text-muted">
						You may permanently delete your account at any time from Settings.
						Account deletion revokes all active sessions, removes personal
						profile data and media, and deletes or anonymizes associated records
						as required by law.
					</p>
				</section>
			</div>

			<div>
				<Link
					to="/"
					className="inline-flex min-h-11 items-center text-sm font-medium text-accent underline underline-offset-4 hover:opacity-80"
				>
					Back to Home
				</Link>
			</div>
		</article>
	);
}

export function NotFoundPage() {
	return (
		<section
			aria-labelledby="not-found-heading"
			className="rounded-xl border border-hairline bg-surface p-8 text-center"
		>
			<p className="font-mono text-xs font-semibold uppercase tracking-widest text-accent">
				404
			</p>
			<h1
				id="not-found-heading"
				className="mt-2 font-display text-3xl font-semibold text-ink"
			>
				Page not found
			</h1>
			<p className="mt-2 text-sm text-muted">
				The page you requested does not exist or has moved.
			</p>
			<div className="mt-6">
				<Link
					to="/"
					className="inline-flex min-h-11 items-center rounded-lg bg-accent px-5 py-2.5 text-sm font-medium text-surface transition-opacity hover:opacity-90"
				>
					Return Home
				</Link>
			</div>
		</section>
	);
}
