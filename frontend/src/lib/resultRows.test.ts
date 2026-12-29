import { describe, expect, it } from 'vitest';
import { planRows, type RowPlan } from './resultRows.ts';

const targets = {
  spotify: { status: 'ok' as const, url: 'https://spotify/track/1' },
  tidal: { status: 'ok_low' as const, url: 'https://tidal/track/2' },
  apple_music: { status: 'not_found' as const },
  bandcamp: { status: 'error' as const, message: 'timeout' }
};
const base = {
  sourceService: 'deezer',
  sourceUrl: 'https://deezer/track/3',
  targets,
  pending: [] as string[],
  preferred: null as string | null,
  hidden: [] as string[],
  order: [] as string[]
};
const ids = (plan: RowPlan) => plan.rows.map((row) => row.id);

describe('planRows', () => {
  it('lists the source first and sets aside services without a link', () => {
    const plan = planRows(base);
    expect(ids(plan)).toEqual(['deezer', 'spotify', 'tidal']);
    expect(plan.rows[0]).toEqual({
      id: 'deezer',
      result: { status: 'ok', url: 'https://deezer/track/3' },
      isSource: true
    });
    expect(plan.notFound).toEqual(['apple_music']);
    expect(plan.failed).toEqual([{ id: 'bandcamp', message: 'timeout' }]);
  });

  it('keeps a service that has not answered as a row', () => {
    const plan = planRows({
      ...base,
      pending: ['spotify', 'tidal', 'apple_music', 'bandcamp', 'qobuz']
    });
    expect(ids(plan)).toEqual(['deezer', 'spotify', 'tidal', 'qobuz']);
    expect(plan.rows.at(-1)).toEqual({ id: 'qobuz', result: null, isSource: false });
  });

  it('keeps the order of the request while answers arrive', () => {
    const plan = planRows({
      ...base,
      targets: { spotify: targets.spotify },
      pending: ['tidal', 'spotify']
    });
    expect(ids(plan)).toEqual(['deezer', 'tidal', 'spotify']);
  });

  it('leaves out the preferred service when its match is exact', () => {
    expect(ids(planRows({ ...base, preferred: 'spotify' }))).toEqual(['deezer', 'tidal']);
  });

  it('keeps the preferred service first when its match is inexact', () => {
    expect(ids(planRows({ ...base, preferred: 'tidal' }))).toEqual(['deezer', 'tidal', 'spotify']);
  });

  it('lists the source once when it is the preferred service', () => {
    expect(ids(planRows({ ...base, preferred: 'deezer' }))).toEqual(['deezer', 'spotify', 'tidal']);
  });

  it('drops hidden services from the rows and from the rest', () => {
    const plan = planRows({ ...base, hidden: ['spotify', 'apple_music'] });
    expect(ids(plan)).toEqual(['deezer', 'tidal']);
    expect(plan.notFound).toEqual([]);
  });

  it('follows the stored order', () => {
    expect(ids(planRows({ ...base, order: ['tidal', 'spotify'] }))).toEqual([
      'deezer',
      'tidal',
      'spotify'
    ]);
  });

  it('reports a failure without a message', () => {
    const plan = planRows({ ...base, targets: { ...targets, bandcamp: { status: 'error' } } as const });
    expect(plan.failed).toEqual([{ id: 'bandcamp', message: null }]);
  });
});
