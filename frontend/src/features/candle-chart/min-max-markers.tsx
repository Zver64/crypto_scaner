import { useComputedColorScheme } from "@mantine/core";
import type { UTCTimestamp } from "lightweight-charts";

import { SeriesMarkers } from "@/components/lightweight-chart";
import { minMaxMarkerOptions } from "@/features/candle-chart/config";
import type { ChartMarker } from "@/features/candle-chart/types";
import { withMinMaxMarkers } from "@/features/candle-chart/utils";

interface MinMaxMarkersProps {
	fractionDigits: number;
	markers?: readonly ChartMarker[];
	maxPrice: number;
	maxTime: UTCTimestamp;
	minPrice: number;
	minTime: UTCTimestamp;
}

// The markers of the candles with the visible extremes among them. The
// extremes are separate values, so the markers are merged again only when one
// of them changes, not on every tick.
export function MinMaxMarkers({
	fractionDigits,
	markers,
	maxPrice,
	maxTime,
	minPrice,
	minTime,
}: MinMaxMarkersProps) {
	const options = minMaxMarkerOptions[useComputedColorScheme("dark")];
	return (
		<SeriesMarkers
			markers={withMinMaxMarkers(
				markers,
				{
					max: { price: maxPrice, time: maxTime },
					min: { price: minPrice, time: minTime },
				},
				options,
				fractionDigits,
			)}
		/>
	);
}
