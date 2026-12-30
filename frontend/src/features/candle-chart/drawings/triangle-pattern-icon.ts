import { createReactComponent } from "@tabler/icons-react";

// A converging triangle with the price swinging inside it, which the icon set
// does not have.
export const TrianglePatternIcon = createReactComponent(
	"outline",
	"triangle-pattern",
	"TrianglePattern",
	[
		["path", { d: "M4 3l17 11l-17 7z", key: "triangle" }],
		["path", { d: "M4 3l4 16.4l4 -11.2l3 8.3", key: "swings" }],
	],
);
