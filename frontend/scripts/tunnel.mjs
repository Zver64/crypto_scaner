// Runs the ngrok agent from PUBLIC_URL (the developer's ngrok domain, loaded
// from the root .env by `node --env-file`) to the Vite development server.
import { spawn } from "node:child_process";

spawn("ngrok", ["http", "3000", `--url=${process.env.PUBLIC_URL}`], {
	stdio: "inherit",
}).on("exit", (code) => process.exit(code ?? 1));
