import equal from "fast-deep-equal";

import type { DrawingPanelAnchor } from "@/features/candle-chart/drawings/types";

export interface PanelAnchorStore {
	get(): DrawingPanelAnchor | null;
	set(anchor: DrawingPanelAnchor | null): void;
	subscribe(listener: () => void): () => void;
}

// Where the selected drawing is on the screen. It changes on every frame of a
// scroll, so only the panel subscribes to it, not the whole chart.
export function createPanelAnchorStore(): PanelAnchorStore {
	const listeners = new Set<() => void>();
	let current: DrawingPanelAnchor | null = null;
	return {
		get: () => current,
		set(anchor) {
			if (equal(current, anchor)) return;
			current = anchor;
			for (const listener of listeners) listener();
		},
		subscribe(listener) {
			listeners.add(listener);
			return () => {
				listeners.delete(listener);
			};
		},
	};
}
