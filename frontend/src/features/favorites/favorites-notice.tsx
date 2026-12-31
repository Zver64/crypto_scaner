import { Button } from "@mantine/core";

import { EmptyState } from "@/components/empty-state";
import type { FavoritesAnalysis } from "@/features/favorites/use-favorites-analysis";

interface FavoritesNoticeProps {
	analysis: FavoritesAnalysis;
	// Fills the free height of a flex column parent.
	fillHeight?: boolean;
}

// Explains why the favorites table is missing.
export function FavoritesNotice({
	analysis: { hasFavorites, isError, isLoading, query },
	fillHeight,
}: FavoritesNoticeProps) {
	if (hasFavorites) {
		return query.isError && !query.data ? (
			<EmptyState
				description="Try again when market data is available."
				fillHeight={fillHeight}
				title="Unable to analyze favorites."
			>
				<Button
					loading={query.isFetching}
					mt="md"
					onClick={() => void query.refetch()}
					variant="light"
				>
					Try again
				</Button>
			</EmptyState>
		) : null;
	}
	if (isError) {
		return (
			<EmptyState
				description="Try again when access and the backend are available."
				fillHeight={fillHeight}
				title="Unable to load favorites."
			/>
		);
	}
	return isLoading ? null : (
		<EmptyState
			description="Use the star in a market table to add one."
			fillHeight={fillHeight}
			title="No favorites yet."
		/>
	);
}
