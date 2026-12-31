import { createReactComponent } from "@tabler/icons-react";

// Price levels with the move they divide, which the icon set does not have.
export const FibRetracementIcon = createReactComponent(
	"outline",
	"fib-retracement",
	"FibRetracement",
	[
		["path", { d: "M3 3h18", key: "level-0" }],
		["path", { d: "M3 9h18", key: "level-1" }],
		["path", { d: "M3 15h18", key: "level-2" }],
		["path", { d: "M3 21h18", key: "level-3" }],
		["path", { d: "M5 21l14 -18", key: "move" }],
	],
);
