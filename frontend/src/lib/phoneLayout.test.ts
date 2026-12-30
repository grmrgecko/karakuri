import { describe, expect, it } from 'vitest';
import { phoneGroups, phoneHeight } from './phoneLayout';
import type { Dashboard, DashboardWidget } from './stores/dashboards';

function widget(id: string, x: number, y: number, extra: Partial<DashboardWidget> = {}): DashboardWidget {
  return { id, x, y, width: 4, height: 2, ...extra } as DashboardWidget;
}

function dashboard(extra: Partial<Dashboard>): Dashboard {
  return { grid_rows: 8, grid_cols: 12, row_height: 60, padding: 10, gap: 8, ...extra } as Dashboard;
}

// The column must read in the order the authored layout does, whatever order
// the placements were stored in.
describe('phoneGroups', () => {
  const ids = (d: Dashboard) => phoneGroups(d).map((g) => [g.section?.id ?? null, g.widgets.map((w) => w.id)]);

  it('puts unsectioned widgets first, then sections in their own order', () => {
    const d = dashboard({
      layout_mode: 'scroll',
      sections: [
        { id: 's2', title: 'Two', sort_order: 1, collapsed: false },
        { id: 's1', title: 'One', sort_order: 0, collapsed: false },
      ] as Dashboard['sections'],
      widgets: [
        widget('d', 0, 0, { section_id: 's2' }),
        widget('c', 0, 0, { section_id: 's1' }),
        widget('b', 6, 1),
        widget('a', 0, 1),
      ],
    });
    expect(ids(d)).toEqual([[null, ['a', 'b']], ['s1', ['c']], ['s2', ['d']]]);
    // Fit draws every widget in one grid, so sections do not split it.
    expect(ids({ ...d, layout_mode: 'fit' })).toEqual([[null, ['d', 'c', 'a', 'b']]]);
  });

  it('reads regions from the top bar down', () => {
    const d = dashboard({
      layout_mode: 'regions',
      widgets: [widget('low', 0, 0, { region: 'bottom_bar' }), widget('high', 0, 5, { region: 'top_bar' })],
    });
    expect(ids(d)).toEqual([[null, ['high', 'low']]]);
  });
});

describe('phoneHeight', () => {
  it('keeps authored rows and never exceeds the screen inside its padding', () => {
    const scroll = dashboard({ layout_mode: 'scroll' });
    // 2 rows of 60 plus the 8 pixel gap between them.
    expect(phoneHeight(widget('a', 0, 0), scroll, 700)).toBe(128);
    // 700 less 10 pixels of padding above and below.
    expect(phoneHeight(widget('a', 0, 0, { height: 40 }), scroll, 700)).toBe(680);
    // 2 of 8 rows on an 800 pixel panel.
    expect(phoneHeight(widget('a', 0, 0), dashboard({ layout_mode: 'fit' }), 700)).toBe(200);
  });
});
