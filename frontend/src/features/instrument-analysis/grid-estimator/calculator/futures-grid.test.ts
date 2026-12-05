import Decimal from "decimal.js";
import { describe, expect, it } from "vitest";

import {
	calculateFuturesGrid,
	type FuturesGridInput,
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
	upperPrice: "4.2",
};

// The same grid of UNIUSD COIN-M with 100 UNI, in 10 USD contracts. Binance
// fills its market orders near the index price, 3.807 then.
const uniusd: FuturesGridInput = {
	...uniusdt,
	contract: "inverse",
	currentPrice: 3.807,
	lot: new Decimal(10),
	maintenanceMarginRate: new Decimal("0.025"),
};

describe("calculateFuturesGrid against Binance", () => {
	it.each([
		{ binance: { liquidation: 2.9987, quantity: 7 }, input: uniusdt },
		{
			binance: { liquidation: 4.6016, quantity: 7 },
			input: { ...uniusdt, currentPrice: 3.81, direction: "short" },
		},
		// Contracts of 10 USD.
		{ binance: { liquidation: 3.238, quantity: 110 }, input: uniusd },
		{
			binance: { liquidation: 4.633, quantity: 110 },
			input: { ...uniusd, direction: "short" },
		},
	] satisfies { binance: object; input: FuturesGridInput }[])(
		"sizes orders and liquidates like Binance %#",
		({ binance, input }) => {
			const result = calculateFuturesGrid(input);

			expect(result.orderQuantity.toNumber()).toBe(binance.quantity);
			// Within how far the price moved while Binance was read.
			expect(result.liquidationPrice?.toNumber()).toBeCloseTo(
				binance.liquidation,
				2,
			);
		},
	);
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
		upperPrice: "121",
	};

	it("sizes orders by the margin one coin of each needs", () => {
		const result = calculateFuturesGrid(longFixture);

		// 331 / (0.8 × 3) + 6 / 0.8 = 145.4167 USDT a coin.
		expect(result.orderQuantity.toFixed(8)).toBe("1.51289398");
	});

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
		expect(long.liquidationPrice?.toFixed(6)).toBe("35.143098");
		// LP = (Q × (115 + 121) + 220) / (2Q × 1.01), Q = 220 / (351 / 2.4 + 20 / 0.8).
		expect(short.liquidationPrice?.toFixed(6)).toBe("201.608911");
	});

	it("never liquidates an unleveraged long", () => {
		expect(
			calculateFuturesGrid({ ...longFixture, leverage: 1 }).liquidationPrice,
		).toBeNull();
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
		{ ...longFixture, leverage: 16 },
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
		upperPrice: "121",
	};

	it("never liquidates an unleveraged short, which hedges its margin", () => {
		expect(calculateFuturesGrid(inverseFixture).liquidationPrice).toBeNull();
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
