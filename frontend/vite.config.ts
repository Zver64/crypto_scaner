import { fileURLToPath } from "node:url";

import babel from "@rolldown/plugin-babel";
import { devtools } from "@tanstack/devtools-vite";
import { tanstackRouter } from "@tanstack/router-plugin/vite";
import viteReact, { reactCompilerPreset } from "@vitejs/plugin-react";
import { defineConfig, loadEnv } from "vite";
import { qrcode } from "vite-plugin-qrcode";

import { developmentSignIn } from "./vite/development-sign-in.ts";

const repositoryRoot = fileURLToPath(new URL("..", import.meta.url));

const config = defineConfig(({ mode }) => {
	const env = loadEnv(mode, repositoryRoot, "");
	const apiTarget =
		process.env.VITE_API_PROXY_TARGET ||
		env.VITE_API_PROXY_TARGET ||
		"http://127.0.0.1:8080";

	return {
		resolve: { tsconfigPaths: true },
		plugins: [
			devtools(),
			tanstackRouter({
				target: "react",
				autoCodeSplitting: true,
				codeSplittingOptions: {
					splitBehavior: ({ routeId }) =>
						routeId === "/instruments/$symbol" ? [] : undefined,
				},
			}),
			viteReact(),
			babel({ presets: [reactCompilerPreset()] }),
			qrcode(),
			developmentSignIn({
				apiTarget,
				botToken: env.TELEGRAM_BOT_TOKEN,
				telegramID: env.ADMIN_TELEGRAM_ID,
			}),
		],
		server: {
			// The ngrok tunnel of the development bot reaches Vite on its domain.
			allowedHosts: [".ngrok-free.dev"],
			proxy: {
				"/api": {
					target: apiTarget,
					ws: true,
				},
				"/health": {
					target: apiTarget,
				},
			},
		},
	};
});

export default config;
