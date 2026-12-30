import Decimal from "decimal.js";
import { describe, expect, it } from "vitest";

import {
	calculateFuturesGrid,
	type FuturesGridEstimate,
	type FuturesGridInput,
	futuresGridCountFits,
	type PositionSide,
} from "@/features/instrument-analysis/grid-estimator/calculator/futures-grid";

// 100 USDT at 10x in 20 arithmetic grids of 3.4–4.2 UNIUSDT, as Binance's
// futures grid form estimates it; the maintenance margin rate is UNIUSDT's.
const uniusdt: FuturesGridInput = {
	contract: "linear",
	currentPrice: 3.811,
	direction: "long",
	gridCount: "20",
	gridType: "arithmetic",
	investment: "100",
	leverage: 10,
	lot: new Decimal(1),
	lowerPrice: "3.4",
	maintenanceMarginRate: new Decimal("0.006"),
	maxLeverage: null,
	upperPrice: "4.2",
};

// The same grid of UNIUSD COIN-M with 100 UNI, in 10 USD contracts.
const uniusd: FuturesGridInput = {
	...uniusdt,
	contract: "inverse",
	currentPrice: 3.798,
	lot: new Decimal(10),
	maintenanceMarginRate: new Decimal("0.025"),
};

function liquidationOf(
	estimate: FuturesGridEstimate,
	side: PositionSide,
): Decimal | null | undefined {
	return estimate.liquidations?.find((liquidation) => liquidation.side === side)
		?.price;
}

// Compares a liquidation with Binance's: within `match` digits of how far the
// price moved while Binance was read, or exactly at the tick, as Binance
// shows COIN-M prices rounded down to their 0.001 tick.
function expectBinanceLiquidation(
	liquidation: Decimal | null | undefined,
	binance: number,
	match: "tick" | number,
) {
	// Prices at the tick are equal within its 3 digits only when they match.
	const shown =
		match === "tick"
			? liquidation?.toDecimalPlaces(3, Decimal.ROUND_DOWN)
			: liquidation;
	expect(shown?.toNumber()).toBeCloseTo(binance, match === "tick" ? 3 : match);
}

describe("calculateFuturesGrid against Binance", () => {
	it.each([
		{
			binance: { liquidation: 2.9987, quantity: 7 },
			match: 2,
			input: uniusdt,
		},
		{
			binance: { liquidation: 4.6016, quantity: 7 },
			match: 2,
			input: { ...uniusdt, currentPrice: 3.81, direction: "short" },
		},
		// Contracts of 10 USD.
		{
			binance: { liquidation: 3.238, quantity: 110 },
			match: "tick",
			input: uniusd,
		},
		// The price moved while Binance was read.
		{
			binance: { liquidation: 4.633, quantity: 110 },
			match: 2,
			input: { ...uniusd, currentPrice: 3.797, direction: "short" },
		},
	] satisfies {
		binance: object;
		match: "tick" | number;
		input: FuturesGridInput;
	}[])(
		"sizes orders and liquidates like Binance %#",
		({ binance, match, input }) => {
			const result = calculateFuturesGrid(input);

			expect(result.orderQuantity.toNumber()).toBe(binance.quantity);
			expectBinanceLiquidation(
				liquidationOf(result, input.direction === "long" ? "long" : "short"),
				binance.liquidation,
				match,
			);
		},
	);

	const neutralUniusd: FuturesGridInput = {
		...uniusd,
		currentPrice: 3.778,
		direction: "neutral",
	};

	it.each([
		{
			binance: { long: 2.5955, quantity: 10, short: 4.99 },
			match: 2,
			input: { ...uniusdt, currentPrice: 3.812, direction: "neutral" },
		},
		// Contracts of 10 USD.
		{
			binance: { long: 2.922, quantity: 140, short: 5.498 },
			match: "tick",
			input: { ...neutralUniusd, currentPrice: 3.807 },
		},
		{
			binance: { long: 2.845, quantity: 140, short: 5.268 },
			match: "tick",
			input: neutralUniusd,
		},
		{
			binance: { long: 2.859, quantity: 430, short: 5.225 },
			match: "tick",
			input: { ...neutralUniusd, investment: "300" },
		},
		{
			binance: { long: 2.887, quantity: 270, short: 5.621 },
			match: "tick",
			input: { ...neutralUniusd, gridCount: "10" },
		},
		{
			binance: { long: 2.777, quantity: 140, short: 5.929 },
			match: "tick",
			input: { ...neutralUniusd, lowerPrice: "3.0", upperPrice: "4.6" },
		},
	] satisfies {
		binance: object;
		match: "tick" | number;
		input: FuturesGridInput;
	}[])(
		"sizes and liquidates a neutral grid like Binance %#",
		({ binance, match, input }) => {
			const result = calculateFuturesGrid(input);

			expect(result.orderQuantity.toNumber()).toBe(binance.quantity);
			expectBinanceLiquidation(
				liquidationOf(result, "long"),
				binance.long,
				match,
			);
			expectBinanceLiquidation(
				liquidationOf(result, "short"),
				binance.short,
				match,
			);
		},
	);

	it("liquidates a side before the orders it never reaches, unlike Binance", () => {
		const result = calculateFuturesGrid({
			...neutralUniusd,
			gridCount: "40",
			lowerPrice: "2.6",
			upperPrice: "5.0",
		});

		expect(result.orderQuantity.toNumber()).toBe(70);
		expectBinanceLiquidation(liquidationOf(result, "short"), 6.318, "tick");
		// The 19 long orders from 3.70 to 2.66 are liquidated at 2.6439, before
		// the price reaches the 2.60 one; Binance shows 2.649 for all 20 filled.
		expect(liquidationOf(result, "long")?.toFixed(4)).toBe("2.6439");
	});
});

describe("calculateFuturesGrid", () => {
	// 100, 110, and 121 at 115: 110 is the nearest level, so orders sit on 100
	// and 121, and a long buys the 121 one at market.
	const longFixture: FuturesGridInput = {
		contract: "linear",
		currentPrice: 115,
		direction: "long",
		gridCount: "2",
		gridType: "geometric",
		investment: "220",
		leverage: 3,
		lot: null,
		lowerPrice: "100",
		maintenanceMarginRate: new Decimal("0.01"),
		maxLeverage: null,
		upperPrice: "121",
	};

	it("sizes orders by the margin one coin of each needs", () => {
		const result = calculateFuturesGrid(longFixture);

		// 331 / (0.8 × 3) + 6 / 0.8 = 145.4167 USDT a coin.
		expect(result.orderQuantity.toFixed(8)).toBe("1.51289398");
	});

	it.each([
		["long", 10, 10],
		["long", 75, 20],
		["neutral", 25, 25],
		["neutral", null, 40],
	] as const)(
		"accepts a %s grid of a contract with maximum leverage %s up to %s×",
		(direction, maxLeverage, expected) => {
			const calculate = (leverage: number) => () =>
				calculateFuturesGrid({
					...longFixture,
					direction,
					leverage,
					maxLeverage,
				});

			expect(calculate(expected)).not.toThrow();
			expect(calculate(expected + 1)).toThrow(
				`Leverage must be from 1 to ${expected}`,
			);
		},
	);

	it("rounds the quantity down to the lot", () => {
		const result = calculateFuturesGrid({
			...longFixture,
			lot: new Decimal("0.1"),
		});

		expect(result.orderQuantity.toString()).toBe("1.5");
	});

	it("liquidates the whole position, every order filled", () => {
		const long = calculateFuturesGrid(longFixture);
		const short = calculateFuturesGrid({
			...longFixture,
			direction: "short",
		});

		// LP = (Q × (100 + 115) − 220) / (2Q × 0.99), Q = 1.51289398.
		expect(long.liquidations?.map(({ side }) => side)).toEqual(["long"]);
		expect(liquidationOf(long, "long")?.toFixed(6)).toBe("35.143098");
		// LP = (Q × (115 + 121) + 220) / (2Q × 1.01), Q = 220 / (351 / 2.4 + 20 / 0.8).
		expect(short.liquidations?.map(({ side }) => side)).toEqual(["short"]);
		expect(liquidationOf(short, "short")?.toFixed(6)).toBe("201.608911");
	});

	it("liquidates a long before the orders it never reaches", () => {
		const result = calculateFuturesGrid({
			...longFixture,
			currentPrice: 4,
			gridCount: "20",
			gridType: "arithmetic",
			investment: "1000",
			leverage: 10,
			lowerPrice: "2",
			upperPrice: "4",
		});

		// The 12 orders from 3.9 to 2.8 are liquidated at 2.7210, before the 2.7
		// one; all 20 filled would be liquidated at 2.5821.
		expect(liquidationOf(result, "long")?.toFixed(4)).toBe("2.7210");
	});

	it("liquidates a long at the order whose fill brings the liquidation there", () => {
		const result = calculateFuturesGrid({
			...longFixture,
			currentPrice: 152,
			gridCount: "11",
			gridType: "arithmetic",
			investment: "1000",
			leverage: 13,
			lowerPrice: "100",
			upperPrice: "155",
		});

		// Liquidated at 114.88 before the 115 order fills, at 115.04 after it.
		expect(liquidationOf(result, "long")?.toString()).toBe("115");
	});

	it("never liquidates an unleveraged long", () => {
		expect(
			calculateFuturesGrid({ ...longFixture, leverage: 1 }).liquidations,
		).toEqual([{ price: null, side: "long" }]);
	});

	it("charges the maker fee on both legs of a trade", () => {
		const long = calculateFuturesGrid(longFixture);
		const short = calculateFuturesGrid({ ...longFixture, direction: "short" });

		// Long: 10% gross − 0.02% × (1 + 1.1).
		expect(long.tradeMinimum.profitPercent.toFixed(6)).toBe("9.958000");
		// Short: 1/11 gross − 0.02% × (1 + 1/1.1).
		expect(short.tradeMinimum.profitPercent.toFixed(6)).toBe("9.052727");
		expect(long.stepPercentMinimum.toString()).toBe("10");
		expect(long.stepPercentMaximum.toString()).toBe("10");
	});

	it("earns the order quantity times the price step", () => {
		const result = calculateFuturesGrid({
			...longFixture,
			gridType: "arithmetic",
			lot: new Decimal("0.1"),
			upperPrice: "120",
		});

		expect(result.tradeMinimum.grossProfit.toString()).toBe(
			result.orderQuantity.times(10).toString(),
		);
		expect(result.stepPercentMinimum.toFixed(6)).toBe("9.090909");
	});

	it.each([
		{ ...longFixture, leverage: 0 },
		{ ...longFixture, leverage: 21 },
		{ ...longFixture, direction: "neutral" as const, leverage: 41 },
		{ ...longFixture, currentPrice: 0 },
		{ ...longFixture, currentPrice: Number.NaN },
		{ ...longFixture, upperPrice: "100" },
		{ ...longFixture, gridCount: "0" },
		{ ...longFixture, investment: "-1" },
		// Less than one lot an order.
		{ ...longFixture, lot: new Decimal(2) },
	])("rejects invalid input %#", (input) => {
		expect(() => calculateFuturesGrid(input)).toThrow(RangeError);
	});
});

describe("futuresGridCountFits", () => {
	// 13, 12, 12, 11, 11, and 10 contracts from 21 to 26 grids.
	const input: FuturesGridInput = {
		...uniusd,
		currentPrice: 3.778,
		direction: "neutral",
	};

	it("finds the nearest counts before the order quantity drops", () => {
		expect(futuresGridCountFits({ ...input, gridCount: "23" }, 2, 60)).toEqual({
			isFit: false,
			next: 24,
			previous: 22,
		});
		expect(futuresGridCountFits({ ...input, gridCount: "24" }, 2, 60)).toEqual({
			isFit: true,
			next: 26,
			previous: 22,
		});
	});

	it("offers the largest count an investment too small for one lot fits", () => {
		expect(
			futuresGridCountFits({ ...input, gridCount: "302" }, 2, 500),
		).toEqual({ isFit: false, next: null, previous: 301 });
	});

	it("keeps to the accepted counts", () => {
		expect(futuresGridCountFits({ ...input, gridCount: "24" }, 24, 24)).toEqual(
			{ isFit: true, next: null, previous: null },
		);
	});

	it("needs a lot", () => {
		expect(
			futuresGridCountFits({ ...input, gridCount: "23", lot: null }, 2, 60),
		).toBeNull();
	});
});

describe("calculateFuturesGrid with inverse contracts", () => {
	const inverseFixture: FuturesGridInput = {
		contract: "inverse",
		currentPrice: 115,
		direction: "short",
		gridCount: "2",
		gridType: "geometric",
		investment: "2",
		leverage: 1,
		lot: null,
		lowerPrice: "100",
		maintenanceMarginRate: new Decimal("0.01"),
		maxLeverage: null,
		upperPrice: "121",
	};

	it("never liquidates an unleveraged short, which hedges its margin", () => {
		expect(calculateFuturesGrid(inverseFixture).liquidations).toEqual([
			{ price: null, side: "short" },
		]);
	});

	it("measures trade profit in the coin", () => {
		const long = calculateFuturesGrid({
			...inverseFixture,
			direction: "long",
		});

		// Q USD between 100 and 110 gains Q × (1/100 − 1/110) coin gross.
		expect(long.tradeMinimum.grossProfit.toFixed(10)).toBe(
			long.orderQuantity
				.times(new Decimal(1).div(110).minus(1 / 121))
				.toFixed(10),
		);
		// Geometric steps share one percent, but not one coin amount.
		expect(long.tradeMinimum.profitPercent.toFixed(8)).toBe(
			long.tradeMaximum.profitPercent.toFixed(8),
		);
		expect(long.tradeMinimum.profit.lt(long.tradeMaximum.profit)).toBe(true);
	});
});
