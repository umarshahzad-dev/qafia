import { API_CLIENT_VERSION } from "@qafia/api-client";

export function App() {
	return (
		<main className="flex min-h-screen flex-col items-center justify-center bg-stone-50 p-8 text-stone-900">
			<h1 className="font-serif text-4xl font-semibold tracking-tight">
				Qafia
			</h1>
			<p className="mt-3 text-sm text-stone-600">
				Multilingual poetry platform scaffold (API client v{API_CLIENT_VERSION})
			</p>
		</main>
	);
}
