export function getInitials(
	displayName?: string | null,
	username?: string | null,
): string {
	const source = (displayName ?? "").trim() || (username ?? "").trim();
	if (!source) {
		return "Q";
	}
	const parts = source.split(/\s+/).filter(Boolean);
	if (parts.length >= 2) {
		const first = Array.from(parts[0] ?? "")[0] ?? "";
		const second = Array.from(parts[1] ?? "")[0] ?? "";
		return `${first}${second}`.toUpperCase();
	}
	return Array.from(source).slice(0, 2).join("").toUpperCase();
}

export interface UserAvatarProps {
	avatarUrl?: string | null;
	displayName?: string | null;
	username?: string | null;
	sizeClass?: string;
	textClass?: string;
}

export function UserAvatar({
	avatarUrl,
	displayName,
	username,
	sizeClass = "h-10 w-10",
	textClass = "text-xs",
}: UserAvatarProps) {
	const label = (displayName ?? "").trim() || (username ?? "").trim() || "Poet";
	if (avatarUrl) {
		return (
			<img
				src={avatarUrl}
				alt={`${label} avatar`}
				className={`${sizeClass} shrink-0 rounded-full border border-hairline bg-subtle object-cover`}
			/>
		);
	}
	return (
		<span
			aria-hidden="true"
			className={`inline-flex ${sizeClass} shrink-0 items-center justify-center rounded-full border border-hairline bg-subtle font-display font-semibold text-ink ${textClass}`}
		>
			{getInitials(displayName, username)}
		</span>
	);
}
