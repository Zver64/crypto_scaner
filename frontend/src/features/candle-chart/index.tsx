import {
	ActionIcon,
	Box,
	Button,
	Center,
	Group,
	Loader,
	SegmentedControl,
	Stack,
	Text,
	useComputedColorScheme,
	useMatches,
} from "@mantine/core";
import { IconMaximize, IconX } from "@tabler/icons-react";
import { CrosshairMode } from "lightweight-charts";
import {
	type CSSProperties,
	useRef,
	useState,
	useSyncExternalStore,
} from "react";

import type { CandleInterval, ChartPlacement } from "@/api/generated/models";
import { ChartCanvas, itemAt, itemIndex } from "@/components/lightweight-chart";
import { blockPadding } from "@/components/page-block/constants";
import { AreaShapeSeries } from "@/features/candle-chart/area-shape-series";
import { CandleSeries } from "@/features/candle-chart/candle-series";
import { ChartBlock } from "@/features/candle-chart/chart-block";
import { timeChartOptions } from "@/features/candle-chart/chart-options";
import { ChartReadout } from "@/features/candle-chart/chart-readout";
import { ComparisonSeries } from "@/features/candle-chart/comparison-series";
import {
	barSpacing,
	candlePaneHeight,
	chartFontSize,
	compactCandlePaneShare,
	compactIndicatorPaneHeight,
	indicatorPaneHeight,
	loadOlderThreshold,
	minVisibleBars,
} from "@/features/candle-chart/config";
import { AnchoredPanel } from "@/features/candle-chart/drawings/anchored-panel";
import { DrawingLayer } from "@/features/candle-chart/drawings/drawing-layer";
import { DrawingPanel } from "@/features/candle-chart/drawings/drawing-panel";
import { DrawingToolbar } from "@/features/candle-chart/drawings/drawing-toolbar";
import { createDrawingEditor } from "@/features/candle-chart/drawings/editor";
import { createPanelAnchorStore } from "@/features/candle-chart/drawings/panel-anchor-store";
import { UndoButtons } from "@/features/candle-chart/drawings/undo-buttons";
import { IndicatorLegend } from "@/features/candle-chart/indicator-legend";
import {
	candleIntervals,
	chartIntervals,
} from "@/features/candle-chart/intervals";
import { LineShapeSeries } from "@/features/candle-chart/line-shape-series";
import { LiveStatus } from "@/features/candle-chart/live-status";
import { MarkersShapeSeries } from "@/features/candle-chart/markers-shape-series";
import { PaneLegend } from "@/features/candle-chart/pane-legend";
import { PriceMeasure } from "@/features/candle-chart/price-measure";
import { RulerButton } from "@/features/candle-chart/ruler-button";
import { SegmentsShapeSeries } from "@/features/candle-chart/segments-shape-series";
import type {
	ChartCandle,
	ChartShapePlace,
	PriceHistoryChartProps,
} from "@/features/candle-chart/types";
import { useChartViewport } from "@/features/candle-chart/use-chart-viewport";
import { usePriceComparison } from "@/features/candle-chart/use-price-comparison";
import { usePriceHistory } from "@/features/candle-chart/use-price-history";
import { useThemeColor } from "@/features/candle-chart/use-theme-color";
import {
	createCandleMarkers,
	createIndicatorLegend,
	isChartCandle,
	lastVisibleCandleIndex,
	shapeUnit,
} from "@/features/candle-chart/utils";
import { VolumeSeries } from "@/features/candle-chart/volume-series";

export type {
	PriceComparison,
	PriceHistorySnapshot,
	PriceHistorySource,
} from "@/features/candle-chart/types";

// Sources deliver chart-ready data (see PriceHistorySnapshot.series) and the
// chart wrappers compare what they receive, so the chart transforms nothing
// while rendering and needs no memoization.
export function PriceHistoryChart({
	actions,
	comparison,
	drawings,
	drawingsEditable = false,
	fillHeight = false,
	interval,
	intervals,
	live = true,
	onIntervalChange,
	priceLevels,
	source,
	symbol,
}: PriceHistoryChartProps) {
	const intervalOptions = chartIntervals
		.filter((value) => !intervals || intervals.includes(value))
		.map((value) => ({ label: candleIntervals[value].letter, value }));
	const [activeCandle, setActiveCandle] = useState<ChartCandle | null>(null);
	const [comparing, setComparing] = useState(false);
	const [editor] = useState(createDrawingEditor);
	const [panelAnchor] = useState(createPanelAnchorStore);
	const { grab, selectedId, tool, unfinished } = useSyncExternalStore(
		editor.subscribe,
		editor.getState,
		editor.getState,
	);
	const measureArmed = tool === "measure";
	const drawing = tool !== null && !measureArmed;
	const aiming = grab === "aim";
	// A chart that only shows the drawings opens over the whole screen to edit
	// them. Its height on the page is kept meanwhile, so the page stays as it is.
	const canFillScreen = drawings !== undefined && !drawingsEditable;
	const blockRef = useRef<HTMLElement>(null);
	const [pageHeight, setPageHeight] = useState<number | null>(null);
	const fullScreen = canFillScreen && pageHeight !== null;
	const editable = drawingsEditable || fullScreen;
	const selectedDrawing =
		editable && (grab === null || grab === "held")
			? drawings?.items.find(({ id }) => id === selectedId)
			: undefined;
	usePriceComparison(comparison, comparing);
	const colorScheme = useComputedColorScheme("dark");
	// Phones give the chart the full card width and size it from the screen.
	// The height is read once, so an opening keyboard does not resize the chart.
	const compact = useMatches(
		{ base: true, sm: false },
		{ getInitialValueInEffect: false },
	);
	const [screenHeight] = useState(() => window.innerHeight);
	const {
		candleCount,
		connection,
		currentPrice,
		error,
		freshness,
		hasMore,
		isLoading,
		isLoadingMore,
		markers,
		series,
	} = usePriceHistory(source, interval);
	const { panes, shapes, units } = series;
	const unitOf = (shape: ChartShapePlace) => shapeUnit(units, shape);
	const themeColor = useThemeColor();
	const candleMarkers = createCandleMarkers(
		markers,
		series.markers,
		themeColor,
	);
	const lines = (placement: ChartPlacement) =>
		shapes.flatMap((shape) =>
			shape.kind === "line" && shape.placement === placement ? [shape] : [],
		);

	const {
		chartRef,
		onBeforeDataChange,
		onVisibleLogicalRangeChange,
		visibleRange,
	} = useChartViewport({
		barWidth: barSpacing,
		data: series.candles,
		hasMore,
		isLoadingMore,
		minVisibleBars,
		onLoadOlder: () => source.loadOlder(interval),
		threshold: loadOlderThreshold,
	});

	const selectInterval = (value: CandleInterval) => {
		setActiveCandle(null);
		onIntervalChange(value);
	};
	const toggleFullScreen = () => {
		if (fullScreen) editor.reset();
		setPageHeight(fullScreen ? null : (blockRef.current?.offsetHeight ?? null));
	};
	// The hovered candle, or else the rightmost visible one. A finger that aims
	// is not on the candle of the crosshair.
	const legendSlotIndex =
		activeCandle && !aiming
			? itemIndex(series.candles, activeCandle.time)
			: lastVisibleCandleIndex(series.candles, visibleRange);
	const legendSlot = itemAt(series.candles, legendSlotIndex);
	const readoutCandle =
		legendSlot && isChartCandle(legendSlot) ? legendSlot : undefined;
	const legends = readoutCandle
		? createIndicatorLegend(series, legendSlotIndex)
		: [];
	const candleLegend = legends.find(({ pane }) => pane === 0);
	// The legend of a pane below the candles, for the shape whose series draws
	// it.
	const paneLegend = (shapeId: string) => {
		const legend = legends.find(
			({ owner, pane }) => pane > 0 && owner === shapeId,
		);
		return legend ? (
			<PaneLegend compact={compact} groups={legend.groups} />
		) : null;
	};
	const hasCandles = candleCount > 0;
	const candleHeight = compact
		? Math.max(
				candlePaneHeight,
				Math.round(screenHeight * compactCandlePaneShare),
			)
		: candlePaneHeight;
	const paneHeight = compact ? compactIndicatorPaneHeight : indicatorPaneHeight;
	const chartHeight = candleHeight + panes.length * paneHeight;
	const baseOptions = timeChartOptions[colorScheme][interval];
	const fills = fillHeight || fullScreen;
	// On the whole screen the chart may be lower than on the page.
	const fillStyle: CSSProperties | undefined = fills
		? {
				display: "flex",
				flex: 1,
				flexDirection: "column",
				minHeight: fullScreen ? 0 : undefined,
			}
		: undefined;
	const chartStyle: CSSProperties = fills
		? { flex: 1, minHeight: fullScreen ? 0 : chartHeight }
		: { height: chartHeight };
	const toolbar =
		drawings && editable ? (
			<DrawingToolbar
				disabled={!drawings.loaded}
				locked={drawings.locked}
				onLockedChange={drawings.setLocked}
				onSelect={editor.selectTool}
				orientation={fullScreen ? "horizontal" : "vertical"}
				tool={tool}
			>
				{fullScreen ? (
					<UndoButtons
						canRedo={!unfinished && drawings.canRedo}
						canUndo={unfinished || drawings.canUndo}
						onRedo={editor.redo}
						onUndo={editor.undo}
					/>
				) : null}
			</DrawingToolbar>
		) : null;
	const panel =
		drawings && selectedDrawing ? (
			<DrawingPanel
				drawing={selectedDrawing}
				editor={editor}
				forFinger={fullScreen}
				locked={drawings.locked}
			/>
		) : null;

	return (
		<ChartBlock
			heldHeight={fullScreen ? pageHeight : null}
			px={compact ? 0 : blockPadding}
			py={blockPadding}
			ref={blockRef}
			style={fillStyle}
		>
			<Stack gap="xs" style={fillStyle}>
				<Group gap="xs" mx={compact ? blockPadding : 0} wrap="nowrap">
					<SegmentedControl<CandleInterval>
						data={intervalOptions}
						flex={1}
						fullWidth
						onChange={selectInterval}
						value={interval}
					/>
					{comparison ? (
						<Button
							onClick={() => setComparing(!comparing)}
							variant={comparing ? "filled" : "default"}
						>
							{comparison.label}
						</Button>
					) : null}
					{actions}
					{/* With drawings, the ruler is in their toolbar. */}
					{drawings ? null : (
						<RulerButton onSelect={editor.selectTool} tool={tool} />
					)}
					{canFillScreen ? (
						<ActionIcon
							aria-label={fullScreen ? "Close" : "Full screen"}
							onClick={toggleFullScreen}
							size="input-sm"
							variant="default"
						>
							{fullScreen ? <IconX size={18} /> : <IconMaximize size={18} />}
						</ActionIcon>
					) : null}
				</Group>
				<Group
					align="stretch"
					flex={fills ? 1 : undefined}
					gap="xs"
					mih={fullScreen ? 0 : undefined}
					wrap="nowrap"
				>
					{fullScreen ? null : toolbar}
					<Box flex={1} miw={0} pos="relative" style={fillStyle}>
						{!hasCandles && !isLoading ? (
							<Text c="dimmed">No closed candles are available.</Text>
						) : null}
						<ChartCanvas
							key={`${symbol}:${interval}`}
							aria-label={`${symbol}: ${interval} candlestick history${live ? " with the current live candle" : " of the completed backtest"}. ${candleCount} candles loaded.${hasMore ? " Scroll left to load older candles." : " Earliest stored candle reached."}`}
							onVisibleLogicalRangeChange={onVisibleLogicalRangeChange}
							options={{
								...baseOptions,
								crosshair: {
									...baseOptions.crosshair,
									// A point of a drawing may be at any price. A finger aims
									// with a crosshair of the drawings.
									mode: aiming
										? CrosshairMode.Hidden
										: drawing || grab === "point"
											? CrosshairMode.Normal
											: baseOptions.crosshair.mode,
								},
								// A finger dragged on the chart moves the measurement or the
								// crosshair instead, and a held drawing moves with the pointer.
								// Two fingers still zoom while one aims.
								handleScale: aiming
									? {
											axisDoubleClickReset: false,
											axisPressedMouseMove: false,
											mouseWheel: true,
											pinch: true,
										}
									: !measureArmed,
								handleScroll: !measureArmed && grab === null,
								layout: {
									...baseOptions.layout,
									fontSize: chartFontSize[compact ? "compact" : "regular"],
									panes: {
										...baseOptions.layout.panes,
										enableResize: !aiming,
									},
								},
								// The left scale belongs to the comparison line.
								leftPriceScale: {
									...baseOptions.leftPriceScale,
									visible: comparing,
								},
							}}
							keepsPaneHeights={editor.tookDoubleClick}
							paneStretchFactors={[
								candleHeight,
								...panes.map(() => paneHeight),
							]}
							ref={chartRef}
							role="img"
							style={{
								...chartStyle,
								// The page must not take the finger from the chart.
								touchAction: fullScreen || aiming ? "none" : undefined,
								width: "100%",
							}}
						>
							{/* Added first so the volume bars are drawn behind the candles. As the
							first series to receive data, it also records the viewport first. */}
							<VolumeSeries
								data={series.volumes}
								onBeforeDataChange={onBeforeDataChange}
								unit={units.volume}
							/>
							<CandleSeries
								currentPrice={currentPrice}
								data={series.candles}
								markers={candleMarkers}
								onActiveCandleChange={setActiveCandle}
								priceLevels={priceLevels}
								priceResolution={series.priceResolution}
								visibleRange={visibleRange}
							>
								<PriceMeasure
									armed={measureArmed}
									blocked={drawing}
									isClickTaken={editor.tookClick}
									onDisarm={() => editor.selectTool(null)}
									onMeasuringChange={editor.setMeasuring}
								/>
								{drawings ? (
									<DrawingLayer
										drawings={drawings}
										editable={editable && drawings.loaded}
										editor={editor}
										interval={interval}
										panelAnchor={panelAnchor}
										slots={series.candles}
									/>
								) : null}
							</CandleSeries>
							{lines("overlay").map((shape) => (
								<LineShapeSeries
									key={shape.id}
									shape={shape}
									unit={unitOf(shape)}
								/>
							))}
							{comparison && comparing ? (
								<ComparisonSeries comparison={comparison} interval={interval} />
							) : null}
							{lines("volume").map((shape) => (
								<LineShapeSeries
									key={shape.id}
									shape={shape}
									unit={unitOf(shape)}
								/>
							))}
							{lines("pane").map((shape) => (
								<LineShapeSeries
									key={shape.id}
									shape={shape}
									unit={unitOf(shape)}
								>
									{paneLegend(shape.id)}
								</LineShapeSeries>
							))}
							{/* Added after the lines whose panes and scales they share, so the
							lines keep the format of their scales. Markers on the candles are
							among the markers of the candles. */}
							{shapes.map((shape) => {
								switch (shape.kind) {
									case "area":
										return <AreaShapeSeries key={shape.id} shape={shape} />;
									case "markers":
										return (
											<MarkersShapeSeries
												key={shape.id}
												shape={shape}
												unit={unitOf(shape)}
											>
												{paneLegend(shape.id)}
											</MarkersShapeSeries>
										);
									case "segments":
										return (
											<SegmentsShapeSeries
												key={shape.id}
												shape={shape}
												unit={unitOf(shape)}
											/>
										);
								}
								return null;
							})}
						</ChartCanvas>
						{/* The status, readout and legend of the candle pane lie over the
						chart, so they take no height of their own and let the pointer
						through. */}
						<Stack
							gap={2}
							left={0}
							maw="75%"
							pl={compact ? blockPadding : 0}
							pos="absolute"
							style={{ pointerEvents: "none", zIndex: 3 }}
							top={0}
						>
							{live ? (
								<LiveStatus
									connection={connection}
									error={error}
									freshness={freshness}
								/>
							) : null}
							{readoutCandle ? <ChartReadout candle={readoutCandle} /> : null}
							{candleLegend ? (
								<IndicatorLegend groups={candleLegend.groups} />
							) : null}
						</Stack>
						{panel === null ? null : fullScreen ? (
							<Box
								bottom={0}
								left={0}
								mx="auto"
								pos="absolute"
								right={0}
								style={{ zIndex: 4 }}
								w="max-content"
							>
								{panel}
							</Box>
						) : (
							<AnchoredPanel anchor={panelAnchor}>{panel}</AnchoredPanel>
						)}
						{isLoading && !hasCandles ? (
							<Center inset={0} pos="absolute">
								<Loader aria-label={`Loading ${interval} candle history`} />
							</Center>
						) : null}
						{/* A filling chart keeps the line's place, so the canvas does not
						resize while older candles load. */}
						{isLoadingMore || fills ? (
							<Text
								c="dimmed"
								size="xs"
								style={isLoadingMore ? undefined : { visibility: "hidden" }}
								ta="center"
							>
								Loading older candles…
							</Text>
						) : null}
					</Box>
				</Group>
				{fullScreen ? <Box className="above-safe-area">{toolbar}</Box> : null}
			</Stack>
		</ChartBlock>
	);
}
