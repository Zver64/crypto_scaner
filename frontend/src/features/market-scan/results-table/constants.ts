import type { UnresolvedInstrumentCode } from "@/api/generated/models";

export const marketCapUnavailableReasons: Record<
	UnresolvedInstrumentCode,
	string
> = {
	market_cap_missing:
		"Market capitalization data is unavailable for this instrument.",
};
