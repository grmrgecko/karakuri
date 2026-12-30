import { DEFAULT_ROW_HEIGHT } from './grid';
import { groupByRegion, REGIONS } from './regionLayout';
import type { Dashboard, DashboardSection, DashboardWidget } from './stores/dashboards';

/** PHONE_QUERY matches the screens a stacked phone layout applies to. */
export const PHONE_QUERY = '(max-width: 600px)';

/**
 * FIT_HEIGHT is the panel height a fit dashboard's rows are measured against
 * when stacked. Fit rows are fractions of a screen and have no height of their
 * own once the column scrolls.
 */
const FIT_HEIGHT = 800;

/** PhoneGroup is a run of stacked widgets, headed by its section when it has one. */
export interface PhoneGroup {
  section: DashboardSection | null;
  widgets: DashboardWidget[];
}

/**
 * phoneGroups orders a dashboard's widgets for one column: row by row, left to
 * right, under the sections or regions they belong to.
 */
export function phoneGroups(dashboard: Dashboard): PhoneGroup[] {
  const widgets = dashboard.widgets ?? [];
  if (dashboard.layout_mode === 'regions') {
    const regions = groupByRegion(widgets);
    return [{ section: null, widgets: REGIONS.flatMap((r) => regions[r.id]) }];
  }

  const ordered = [...widgets].sort((a, b) => a.y - b.y || a.x - b.x);
  // Sections belong to the scrolling layout; fit draws every widget together.
  if (dashboard.layout_mode !== 'scroll') return [{ section: null, widgets: ordered }];

  const sections = [...(dashboard.sections ?? [])].sort((a, b) => a.sort_order - b.sort_order);
  return [
    { section: null, widgets: ordered.filter((w) => !w.section_id) },
    ...sections.map((section) => ({ section, widgets: ordered.filter((w) => w.section_id === section.id) })),
  ];
}

/**
 * phoneHeight is a stacked widget's pixel height: its authored rows, but never
 * more than the screen, so one widget cannot fill the scroll area.
 */
export function phoneHeight(widget: DashboardWidget, dashboard: Dashboard, screenHeight: number): number {
  const gap = dashboard.gap ?? 8;
  const rows = Math.max(1, widget.height);
  const fit = dashboard.layout_mode !== 'scroll' && dashboard.layout_mode !== 'regions';
  const height = fit
    ? (rows / Math.max(1, dashboard.grid_rows)) * FIT_HEIGHT
    : rows * (dashboard.row_height || DEFAULT_ROW_HEIGHT) + (rows - 1) * gap;
  const available = screenHeight - 2 * (dashboard.padding ?? 8);
  return Math.round(available > 0 ? Math.min(height, available) : height);
}
