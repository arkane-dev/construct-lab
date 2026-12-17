import adapter from '@sveltejs/adapter-static';
import { sveltekit } from '@sveltejs/kit/vite';
import { defineConfig, type ProxyOptions } from 'vite';

// Dev only: `npm run dev` against a real Python service and a local model, instead of stubs.
//   RC_DEV_SIDECAR=http://127.0.0.1:8765 RC_DEV_TOKEN=... RC_DEV_LIBRARY=~/Research/library
//   RC_DEV_MODEL=qwen3-30b-a3b-16k:latest  (through Ollama at RC_DEV_OLLAMA, default localhost:11434)
// The token stays in this process: the page never sees it.
const env = process.env;
const proxy: Record<string, ProxyOptions> = {};
if (env.RC_DEV_SIDECAR && env.RC_DEV_TOKEN) {
	proxy['/dev-sidecar'] = {
		target: env.RC_DEV_SIDECAR,
		rewrite: (p) => p.replace(/^\/dev-sidecar/, ''),
		headers: { Authorization: `Bearer ${env.RC_DEV_TOKEN}` }
	};
}
if (env.RC_DEV_MODEL) {
	proxy['/dev-ollama'] = { target: env.RC_DEV_OLLAMA ?? 'http://localhost:11434', rewrite: (p) => p.replace(/^\/dev-ollama/, '') };
}

export default defineConfig({
	plugins: [
		sveltekit({
			compilerOptions: {
				// Force runes mode for the project, except for libraries. Can be removed in svelte 6.
				runes: ({ filename }) =>
					filename.split(/[/\\]/).includes('node_modules') ? undefined : true
			},
			adapter: adapter(), // hash router already emits a single index.html for Wails to serve
			router: { type: 'hash' } // #/settings style URLs: no server needed for deep links
		}),
		{
			// Dev only: library PDFs from RC_DEV_LIBRARY, as the app's file server gives them.
			name: 'rc-dev-library-files',
			apply: 'serve',
			configureServer(server) {
				const root = env.RC_DEV_LIBRARY;
				if (!root) return;
				server.middlewares.use('/library-files', async (req, res, next) => {
					const { createReadStream, existsSync } = await import('node:fs');
					const { join, normalize } = await import('node:path');
					const rel = normalize(decodeURIComponent((req.url ?? '').split('?')[0])).replace(/^(\.\.[/\\])+/, '');
					const file = join(root, 'papers', rel);
					if (!file.startsWith(join(root, 'papers')) || !file.endsWith('.pdf') || !existsSync(file)) return next();
					res.setHeader('Content-Type', 'application/pdf');
					createReadStream(file).pipe(res);
				});
			}
		}
	],
	define: {
		'import.meta.env.VITE_RC_DEV_SIDECAR': JSON.stringify(env.RC_DEV_SIDECAR && env.RC_DEV_TOKEN ? '1' : ''),
		'import.meta.env.VITE_RC_DEV_MODEL': JSON.stringify(env.RC_DEV_MODEL ?? '')
	},
	server: { proxy }
});
