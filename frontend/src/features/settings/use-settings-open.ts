import { useMatch } from "@tanstack/react-router";

// Whether any page of the administrator settings is open.
export function useSettingsOpen(): boolean {
	return useMatch({ from: "/admin", shouldThrow: false }) !== undefined;
}
