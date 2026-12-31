import { useLayoutEffect } from "react";

import {
	priceFormatInUnit,
	useSeriesLifecycle,
	useSeriesUnit,
} from "@/components/lightweight-chart";
import type { ValueResolution } from "@/features/candle-chart/types";
import { axisPriceFormat } from "@/features/candle-chart/utils";

interface AxisPriceFormatProps {
	resolution: ValueResolution;
}

// The axis price format of the series it is inside. Its formatter is created
// and applied only when the resolution's values or the unit change, so live
// ticks, which bring a new resolution object, do not reconfigure the series.
export function AxisPriceFormat({
	resolution: { base, fractionDigits, minMove },
}: AxisPriceFormatProps) {
	const series = useSeriesLifecycle();
	const unit = useSeriesUnit();
	useLayoutEffect(() => {
		series.api().applyOptions({
			priceFormat: priceFormatInUnit(
				axisPriceFormat({ base, fractionDigits, minMove }),
				unit,
			),
		});
	}, [series, base, fractionDigits, minMove, unit]);
	return null;
}
