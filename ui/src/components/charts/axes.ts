/**
 * The text of every chart's axis labels, as an axis's tick prop. Recharts draws
 * the labels outside the axis element, so a className on the axis does not size
 * them.
 */
export const axisTick = { fill: "hsl(var(--muted-foreground))", fontSize: "0.75rem" };

/** A tooltip's itemSorter that lists the series in the order the chart declares them. */
export const seriesOrder = () => 0;
