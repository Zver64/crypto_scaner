import {
	createTheme,
	DEFAULT_THEME,
	mergeMantineTheme,
	Modal,
	NumberInput,
	Tooltip,
	type TooltipCssVariables,
} from "@mantine/core";
import { themeToVars } from "@mantine/vanilla-extract";

export const theme = createTheme({
	defaultRadius: "md",
	fontFamily:
		"Inter, ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, sans-serif",
	primaryColor: "teal",
	colors: {
		// Almost black with a faint cold tone, so the charts stand out.
		dark: [
			"#d4d4d8",
			"#b4b4bb",
			"#8e8e96",
			"#6a6a72",
			"#36363c",
			"#29292e",
			"#1c1c20",
			"#121215",
			"#050506",
			"#020203",
		],
	},
	components: {
		// On the black page the shadow is invisible, so a border marks the edges.
		Modal: Modal.extend({
			styles: (theme, { fullScreen }) => ({
				content: {
					border: fullScreen
						? undefined
						: `1px solid ${themeToVars(theme).colors.defaultBorder}`,
				},
			}),
		}),
		NumberInput: NumberInput.extend({ defaultProps: { hideControls: true } }),
		// Mantine inverts tooltip colors in the dark scheme (light gray, black
		// text); use the dark surface instead so tooltips match the app.
		Tooltip: Tooltip.extend({
			vars: (theme) => {
				const { colors } = themeToVars(theme);
				return {
					tooltip: {
						"--tooltip-bg": colors.dark[5],
						"--tooltip-color": colors.dark[0],
					} satisfies Partial<Record<TooltipCssVariables["tooltip"], string>>,
				};
			},
		}),
	},
});

// The complete app theme, for code that needs its values outside React, such
// as chart colors drawn on a canvas.
export const resolvedTheme = mergeMantineTheme(DEFAULT_THEME, theme);

const { dark } = resolvedTheme.colors;

// Each part of the Telegram frame has the color of the app surface it touches:
// the app header (the Mantine body color) or the page (styles.css).
export const telegramFrameColors = {
	background: dark[8],
	bottomBar: dark[8],
	header: dark[7],
};
