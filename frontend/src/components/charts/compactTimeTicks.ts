import type { Scale } from 'chart.js'

// Keep full dates in the dataset and tooltip, abbreviating only the axis.
export const compactTimeTicks = {
  maxRotation: 0,
  autoSkipPadding: 12,
  callback(this: Scale, value: number | string): string {
    const label = this.getLabelForValue(Number(value))
    return label.replace(/^\d{4}-(\d{2})-(\d{2})(?:[T ](\d{2}:\d{2}))?$/, (_, month, day, time) =>
      time ? `${month}/${day} ${time}` : `${month}/${day}`
    )
  }
}
