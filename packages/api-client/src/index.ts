// shortcut: placeholder API client contract until M0-3 exports apps/api/openapi.yaml.
export const API_CLIENT_VERSION = "0.1.0" as const;

export interface ApiClientPlaceholder {
	readonly version: typeof API_CLIENT_VERSION;
}
