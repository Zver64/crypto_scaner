import {
	useCanGoBack,
	useMatch,
	useNavigate,
	useRouter,
} from "@tanstack/react-router";

// Leaves the open coin page; null on other pages. A coin opened directly (a
// link or a reload) has no page to go back to, so it returns to
// Favorites with its volatility settings.
export function useCoinBack(): (() => void) | null {
	const search = useMatch({
		from: "/instruments/$symbol",
		select: (match) => match.search,
		shouldThrow: false,
	});
	const router = useRouter();
	const navigate = useNavigate();
	const canGoBack = useCanGoBack();
	if (!search) return null;
	return () => {
		if (canGoBack) {
			router.history.back();
		} else {
			void navigate({ to: "/favorites", search });
		}
	};
}
