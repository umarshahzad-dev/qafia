declare module "node:child_process" {
	export function execFileSync(
		file: string,
		args: readonly string[],
		options: { cwd?: string; encoding: "utf8" },
	): string;
}

declare module "node:fs/promises" {
	export function readFile(path: string): Promise<Uint8Array>;
}

declare module "node:path" {
	export function dirname(p: string): string;
	export function resolve(...paths: string[]): string;
}

declare module "node:url" {
	export function fileURLToPath(url: string | URL): string;
}
