// Inputs that take no typed text, such as the radio buttons of a segmented
// control.
const textlessInputTypes = new Set([
	"button",
	"checkbox",
	"color",
	"file",
	"image",
	"radio",
	"range",
	"reset",
	"submit",
]);

// Whether keys pressed on the element edit its value.
export function isTextField(target: EventTarget | null): boolean {
	if (target instanceof HTMLInputElement) {
		return !textlessInputTypes.has(target.type);
	}
	return (
		target instanceof HTMLTextAreaElement ||
		target instanceof HTMLSelectElement ||
		(target instanceof HTMLElement && target.isContentEditable)
	);
}
