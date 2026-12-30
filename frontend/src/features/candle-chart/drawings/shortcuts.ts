import type { DrawingCommand } from "@/features/candle-chart/drawings/types";

type KeyPress = Pick<
	KeyboardEvent,
	"altKey" | "code" | "ctrlKey" | "key" | "metaKey" | "shiftKey"
>;

// The command of a key press. Combinations go by the physical key, so they
// work in every keyboard layout.
export function drawingCommand({
	altKey,
	code,
	ctrlKey,
	key,
	metaKey,
	shiftKey,
}: KeyPress): DrawingCommand | null {
	if (altKey) return null;
	if (ctrlKey || metaKey) {
		if (code === "KeyZ") return shiftKey ? "redo" : "undo";
		if (shiftKey) return null;
		if (code === "KeyC") return "copy";
		return code === "KeyV" ? "paste" : null;
	}
	if (key === "Escape") return "cancel";
	return key === "Delete" || key === "Backspace" ? "remove" : null;
}
