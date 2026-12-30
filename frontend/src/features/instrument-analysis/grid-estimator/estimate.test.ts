import Decimal from "decimal.js";
import { describe, expect, it } from "vitest";

import type { GridLimitsResponse } from "@/api/generated/models";
import type { PositionDirection } from "@/features/instrument-analysis/grid-estimator/calculator/types";
import {
	calculateFuturesGridInput,
	calculateSpotGridInput,
	futuresGridEstimateValues,
	gridMarketEstimate,
	gridMinimumInvestment,
	liquidationRangeBar,
	profitSplitRows,
	spotGridEstimateValues,
	spotGridProfitSplits,
} from "@/features/instrument-analysis/grid-estimator/estimate";

const validInput = {
	lowerPrice: "100",
	upperPrice: "120",
	gridCount: "2",
	investment: "220",
};

const zeroValues = {
	orderQuantity: null,
	profitSplits: [
		{
			cleanProfit: "0 USDT",
			cleanSegmentPercent: 0,
			cleanReturnPercent: "0% per trade",
			feeCost: "0 USDT",
			feeSegmentPercent: 0,
			feeShareOfGross: "0% of gross",
			isLoss: false,
		},
	],
};

describe("calculateSpotGridInput", () => {
	it.each(Object.keys(validInput) as (keyof typeof validInput)[])(
		"clears the estimate for partial input missing %s",
		(field) => {
			const calculation = calculateSpotGridInput(
				{
					...validInput,
					[field]: "",
				},
				"arithmetic",
			);

			expect(calculation).toBeNull();
			expect(spotGridEstimateValues(calculation?.estimate ?? null)).toEqual(
				zeroValues,
			);
		},
	);

	it("calculates a geometric grid with a single constant profit per step", () => {
		const calculation = calculateSpotGridInput(
			{ ...validInput, upperPrice: "121" },
			"geometric",
		);

		expect(calculation?.error).toBeNull();
		expect(spotGridEstimateValues(calculation?.estimate ?? null)).toEqual({
			orderQuantity: null,
			profitSplits: [
				{
					cleanProfit: "10.76 USDT",
					cleanSegmentPercent: 97.8011,
					cleanReturnPercent: "9.78% per trade",
					feeCost: "0.2419 USDT",
					feeSegmentPercent: 2.1989,
					feeShareOfGross: "2.199% of gross",
					isLoss: false,
					label: "Grid step",
					stepPercent: "10%",
				},
			],
		});
	});

	it("labels arithmetic lowest- and highest-profit trades by their steps", () => {
		const calculation = calculateSpotGridInput(validInput, "arithmetic");
		expect(calculation?.estimate).not.toBeNull();
		if (!calculation?.estimate) return;

		expect(spotGridProfitSplits(calculation.estimate)).toEqual([
			{
				cleanProfit: "9.76 USDT",
				cleanSegmentPercent: 97.6012,
				cleanReturnPercent: "8.873% per trade",
				feeCost: "0.2399 USDT",
				feeSegmentPercent: 2.3988,
				feeShareOfGross: "2.399% of gross",
				isLoss: false,
				label: "Lowest grid step",
				stepPercent: "9.091%",
			},
			{
				cleanProfit: "10.76 USDT",
				cleanSegmentPercent: 97.8011,
				cleanReturnPercent: "9.78% per trade",
				feeCost: "0.2419 USDT",
				feeSegmentPercent: 2.1989,
				feeShareOfGross: "2.199% of gross",
				isLoss: false,
				label: "Highest grid step",
				stepPercent: "10%",
			},
		]);
	});

	it("scales split amounts with investment without changing fee shares", () => {
		const original = calculateSpotGridInput(validInput, "arithmetic");
		const doubled = calculateSpotGridInput(
			{ ...validInput, investment: "440" },
			"arithmetic",
		);
		if (!original?.estimate || !doubled?.estimate) return;

		const originalSplits = spotGridProfitSplits(original.estimate);
		const doubledSplits = spotGridProfitSplits(doubled.estimate);
		expect(doubledSplits.map((split) => split.cleanProfit)).toEqual([
			"19.52 USDT",
			"21.52 USDT",
		]);
		expect(doubledSplits.map((split) => split.feeShareOfGross)).toEqual(
			originalSplits.map((split) => split.feeShareOfGross),
		);
		expect(doubledSplits.map((split) => split.feeSegmentPercent)).toEqual(
			originalSplits.map((split) => split.feeSegmentPercent),
		);
	});

	it("caps the fee bar and exposes a net loss when fees exceed gross", () => {
		const calculation = calculateSpotGridInput(
			{
				lowerPrice: "100",
				upperPrice: "100.1",
				gridCount: "1",
				investment: "100",
			},
			"geometric",
		);
		if (!calculation?.estimate) return;

		expect(spotGridProfitSplits(calculation.estimate)).toEqual([
			{
				cleanProfit: "-0.1001 USDT",
				cleanSegmentPercent: 0,
				cleanReturnPercent: "-0.1001% per trade",
				feeCost: "0.2001 USDT",
				feeSegmentPercent: 100,
				feeShareOfGross: "200.1% of gross",
				isLoss: true,
				label: "Grid step",
				stepPercent: "0.1%",
			},
		]);
	});

	it("clears a valid estimate after cleared or invalid input", () => {
		const validCalculation = calculateSpotGridInput(validInput, "arithmetic");

		expect(validCalculation?.estimate).not.toBeNull();

		const clearedCalculation = calculateSpotGridInput(
			{
				...validInput,
				investment: "",
			},
			"arithmetic",
		);
		expect(clearedCalculation).toBeNull();
		expect(
			spotGridEstimateValues(clearedCalculation?.estimate ?? null),
		).toEqual(zeroValues);

		const invalidCalculation = calculateSpotGridInput(
			{
				...validInput,
				upperPrice: "100",
			},
			"arithmetic",
		);
		expect(invalidCalculation?.estimate).toBeNull();
		expect(invalidCalculation?.error).toContain("Upper price");
		expect(
			spotGridEstimateValues(invalidCalculation?.estimate ?? null),
		).toEqual(zeroValues);
	});
});

describe("calculateFuturesGridInput", () => {
	const options = {
		currentPrice: 105,
		direction: "short",
		gridType: "geometric",
		leverage: 3,
	} as const;
	const futuresInput = { ...validInput, upperPrice: "121", gridCount: "2" };
	const linearTerms = {
		contract: "linear",
		lot: null,
		maintenanceMarginRate: null,
		maxLeverage: null,
	} as const;

	it("shows USDT-M geometric trades, which differ in USDT by level", () => {
		const calculation = calculateFuturesGridInput(
			futuresInput,
			options,
			linearTerms,
		);
		const values = futuresGridEstimateValues(
			calculation?.estimate ?? null,
			"usdm",
			"BTC",
			null,
		);

		expect(calculation?.error).toBeNull();
		expect(
			values.profitSplits.map(({ label, stepPercent }) => [label, stepPercent]),
		).toEqual([
			["Lowest grid step", "10%"],
			["Highest grid step", "10%"],
		]);
	});

	it("labels the lowest- and highest-profit arithmetic trades by their steps", () => {
		const calculation = calculateFuturesGridInput(
			futuresInput,
			{
				...options,
				gridType: "arithmetic",
			},
			linearTerms,
		);

		expect(
			futuresGridEstimateValues(
				calculation?.estimate ?? null,
				"usdm",
				"BTC",
				null,
			).profitSplits.map((split) => split.label),
		).toEqual(["Lowest grid step", "Highest grid step"]);
	});

	it("shows COIN-M geometric trades in the coin, which differ by level", () => {
		const estimate = gridMarketEstimate(
			"coinm",
			{ ...futuresInput, investment: "2" },
			options,
			"BTC",
			null,
		);

		expect(estimate.error).toBeNull();
		expect(
			estimate.values.profitSplits.map(
				({ cleanProfit, label, stepPercent }) => [
					label,
					stepPercent,
					cleanProfit,
				],
			),
		).toEqual([
			["Lowest grid step", "10%", "0.1372 BTC"],
			["Highest grid step", "10%", "0.151 BTC"],
		]);
	});

	it("reports a missing current price as an input error", () => {
		const calculation = calculateFuturesGridInput(
			futuresInput,
			{
				...options,
				currentPrice: null,
			},
			linearTerms,
		);

		expect(calculation?.estimate).toBeNull();
		expect(calculation?.error).toBe("The current price is unavailable");
	});
});

describe("gridMarketEstimate", () => {
	it.each([
		["usdm", 3.812, "Order quantity: 10 UNI"],
		["coinm", 3.807, "Order quantity: 14 contracts"],
		// Without the contract value, unrounded.
		["coinm", 3.807, "Order quantity: 144.2 USD", null],
	] as const)(
		"shows the %s order quantity of Binance's neutral UNI grid",
		(market, currentPrice, expected, contractSize: number | null = 10) => {
			const uni: GridLimitsResponse = {
				coinm: contractSize
					? {
							contract_size: contractSize,
							equal_qty_precision: 0,
							maintenance_margin_rate: null,
							mark_price: 3.807,
							max_leverage: null,
							min_qty: 1,
							step_size: 1,
							symbol: "UNIUSD_PERP",
							tick_size: 0.001,
						}
					: null,
				spot: {
					ask_multiplier_up: 5,
					average_price: 3.81,
					bid_multiplier_down: 0.2,
					max_price: 0,
					min_notional: 5,
					min_price: 0.001,
					min_qty: 0.01,
					step_size: 0.01,
					tick_size: 0.001,
				},
				symbol: "UNIUSDT",
				usdm: {
					maintenance_margin_rate: null,
					mark_price: 3.812,
					max_leverage: null,
					min_notional: 5,
					min_qty: 1,
					step_size: 1,
					symbol: "UNIUSDT",
					tick_size: 0.001,
				},
			};

			expect(
				gridMarketEstimate(
					market,
					{
						gridCount: "20",
						investment: "100",
						lowerPrice: "3.4",
						upperPrice: "4.2",
					},
					{
						currentPrice,
						direction: "neutral",
						gridType: "arithmetic",
						leverage: 10,
					},
					"UNI",
					uni,
				).values.orderQuantity,
			).toBe(expected);
		},
	);

	// 1000 USDT at 10x in 20 geometric grids of 45000–55000 BTCUSDT.
	const btcEstimate = (direction: PositionDirection, rate: number | null) =>
		gridMarketEstimate(
			"usdm",
			{
				gridCount: "20",
				investment: "1000",
				lowerPrice: "45000",
				upperPrice: "55000",
			},
			{ currentPrice: 48861.8, direction, gridType: "geometric", leverage: 10 },
			"BTC",
			{
				coinm: null,
				spot: {
					ask_multiplier_up: 5,
					average_price: 48861.8,
					bid_multiplier_down: 0.2,
					max_price: 0,
					min_notional: 5,
					min_price: 0.01,
					min_qty: 0.00001,
					step_size: 0.00001,
					tick_size: 0.01,
				},
				symbol: "BTCUSDT",
				usdm: {
					maintenance_margin_rate: rate,
					mark_price: 48861.8,
					max_leverage: rate === null ? null : 10,
					min_notional: 50,
					min_qty: 0.001,
					step_size: 0.001,
					symbol: "BTCUSDT",
					tick_size: 0.1,
				},
			},
		).futuresEstimate;

	it.each([
		// Binance shows 58889.3 and 38112.6: it rounds the levels to the tick.
		["short", 0.004, "58889.5"],
		["long", 0.004, "38117.8"],
		// The whole position is filled, so the price moves by the ratio of
		// 1 ± rate: 58889.5 × 1.004 / 1.05 and 38117.8 × 0.996 / 0.95.
		["short", 0.05, "56309.6"],
		["long", 0.05, "39963.5"],
	] as const)(
		"liquidates a %s grid at the contract's maintenance margin rate of %s",
		(direction, rate, expected) => {
			expect(
				btcEstimate(direction, rate)?.liquidations?.[0].price?.toFixed(1),
			).toBe(expected);
		},
	);

	it("has no liquidation without the contract's maintenance margin rate", () => {
		const estimate = btcEstimate("short", null);

		expect(estimate).not.toBeNull();
		expect(estimate?.liquidations).toBeNull();
	});
});

describe("liquidationRangeBar", () => {
	const lower = new Decimal(100);
	const upper = new Decimal(200);

	it("places a liquidation below the grid on a padded common scale", () => {
		const bar = liquidationRangeBar(lower, upper, 150, [
			{ price: new Decimal(80), side: "long" },
		]);

		// The scale spans 80–200 with 6 on each side.
		expect(bar.liquidationPositions[0]).toBeCloseTo((6 / 132) * 100);
		expect(bar.gridStartPosition).toBeCloseTo((26 / 132) * 100);
		expect(bar.gridEndPosition).toBeCloseTo((126 / 132) * 100);
		expect(bar.currentPosition).toBeCloseTo((76 / 132) * 100);
		expect(bar.isInsideGrid).toBe(false);
		expect(bar.summary).toBe("Liquidation 20% below the lower price");
	});

	it("measures a short liquidation above the upper price", () => {
		const bar = liquidationRangeBar(lower, upper, 150, [
			{ price: new Decimal(250), side: "short" },
		]);

		expect(bar.summary).toBe("Liquidation 25% above the upper price");
		expect(bar.liquidationPositions[0]).toBeGreaterThan(bar.gridEndPosition);
	});

	it("flags a liquidation inside the grid range", () => {
		const bar = liquidationRangeBar(lower, upper, 190, [
			{ price: new Decimal(120), side: "long" },
		]);

		expect(bar.isInsideGrid).toBe(true);
		expect(bar.summary).toBe("Liquidation inside the grid range");
	});

	it("shows only the grid without a liquidation price", () => {
		const bar = liquidationRangeBar(lower, upper, null, [
			{ price: null, side: "long" },
		]);

		expect(bar.liquidationPositions[0]).toBeNull();
		expect(bar.currentPosition).toBeNull();
		expect(bar.gridStartPosition).toBeCloseTo((5 / 110) * 100);
		expect(bar.summary).toBe("No liquidation");
	});

	it("spans and describes both liquidations of a neutral grid", () => {
		const bar = liquidationRangeBar(lower, upper, 150, [
			{ price: new Decimal(80), side: "long" },
			{ price: new Decimal(250), side: "short" },
		]);

		// The scale spans 80–250 with 8.5 on each side.
		expect(bar.liquidationPositions[0]).toBeCloseTo((8.5 / 187) * 100);
		expect(bar.liquidationPositions[1]).toBeCloseTo((178.5 / 187) * 100);
		expect(bar.summary).toBe(
			"Liquidation 20% below the lower price; Liquidation 25% above the upper price",
		);
	});
});

describe("profitSplitRows", () => {
	it("leaves a single trade unlabelled", () => {
		const colors = { fee: "orange", profit: "green" };
		const rows = profitSplitRows(
			spotGridEstimateValues(null).profitSplits,
			colors,
		);

		expect(rows.map(({ key, label }) => ({ key, label }))).toEqual([
			{ key: "every-trade", label: undefined },
		]);
	});
});

describe("gridMinimumInvestment", () => {
	// Cases checked against Binance bots: BTC, 55000–70000, 100 arithmetic
	// grids, 10× leverage.
	const input = {
		gridCount: "100",
		investment: "1000",
		lowerPrice: "55000",
		upperPrice: "70000",
	};
	const spot = {
		ask_multiplier_up: 5,
		average_price: 62530,
		bid_multiplier_down: 0.2,
		max_price: 0,
		min_notional: 5,
		min_price: 0.01,
		min_qty: 0.00001,
		step_size: 0.00001,
		tick_size: 0.01,
	};
	const usdm = {
		maintenance_margin_rate: null,
		mark_price: 62432,
		max_leverage: null,
		min_notional: 50,
		min_qty: 0.001,
		step_size: 0.001,
		symbol: "BTCUSDT",
		tick_size: 0.1,
	};
	const coinm = {
		contract_size: 100,
		equal_qty_precision: 4,
		maintenance_margin_rate: null,
		mark_price: 62322.4,
		max_leverage: null,
		min_qty: 1,
		step_size: 1,
		symbol: "BTCUSD_PERP",
		tick_size: 0.1,
	};
	const limits: GridLimitsResponse = { coinm, spot, symbol: "BTCUSDT", usdm };
	const minimum = (
		market: "spot" | "usdm" | "coinm",
		direction: PositionDirection,
		limitsOverride: Partial<GridLimitsResponse> = {},
	) =>
		gridMinimumInvestment(
			market,
			input,
			{ direction, gridType: "arithmetic", leverage: 10 },
			{ ...limits, ...limitsOverride },
		)?.toFixed();

	it("reserves the spot orders at the average price", () => {
		// (606.022 + 1.5 × 0.0001 × 62530) / 0.95 = 647.79105…
		expect(minimum("spot", "long")).toBe("647.8");
	});

	it.each([
		[62432, "long", "1032.5"],
		[62427.1982009, "long", "1032.8"],
		[80000, "long", "789.1"],
		[80000, "short", "3219.4"],
		[50000, "long", "2367.2"],
		[50000, "short", "789.1"],
	] as const)(
		"reserves USDT-M margin at mark price %s for a %s grid",
		(markPrice, direction, expected) => {
			expect(
				minimum("usdm", direction, {
					usdm: { ...usdm, mark_price: markPrice },
				}),
			).toBe(expected);
		},
	);

	// UNI, 3.4–4.2 in 20 arithmetic grids at 10×, against Binance: a neutral
	// grid margins every level at its price, whatever the mark price.
	it.each([
		["usdm", "19.95"],
		["coinm", "6.9362"],
	] as const)("reserves %s margin for a neutral grid", (market, expected) => {
		const uni: GridLimitsResponse = {
			coinm: {
				...coinm,
				contract_size: 10,
				mark_price: 3.807,
				symbol: "UNIUSD_PERP",
				tick_size: 0.001,
			},
			spot,
			symbol: "UNIUSDT",
			usdm: {
				maintenance_margin_rate: null,
				mark_price: 3.812,
				max_leverage: null,
				min_notional: 5,
				min_qty: 1,
				step_size: 1,
				symbol: "UNIUSDT",
				tick_size: 0.001,
			},
		};

		expect(
			gridMinimumInvestment(
				market,
				{ ...input, lowerPrice: "3.4", upperPrice: "4.2", gridCount: "20" },
				{ direction: "neutral", gridType: "arithmetic", leverage: 10 },
				uni,
			)?.toFixed(),
		).toBe(expected);
	});

	it.each([
		[62322.4, "long", "0.0269"],
		[62333, "short", "0.0267"],
	] as const)(
		"reserves COIN-M margin at mark price %s for a %s grid",
		(markPrice, direction, expected) => {
			expect(
				minimum("coinm", direction, {
					coinm: { ...coinm, mark_price: markPrice },
				}),
			).toBe(expected);
		},
	);

	it("has no minimum without the market's limits or a valid range", () => {
		expect(minimum("usdm", "long", { usdm: null })).toBeUndefined();
		expect(
			gridMinimumInvestment(
				"spot",
				{ ...input, upperPrice: "50000" },
				{ direction: "long", gridType: "arithmetic", leverage: 10 },
				limits,
			),
		).toBeNull();
	});
});
