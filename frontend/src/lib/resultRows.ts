import type { ConvertResponse, TargetResult } from '#lib/api/types.ts';
import { byServiceOrder } from '#lib/serviceOrder.ts';

export interface RowPlan {
  rows: Array<{ id: string; result: TargetResult | null; isSource: boolean }>;
  notFound: string[];
  failed: Array<{ id: string; message: string | null }>;
}

export function planRows({
  sourceService,
  sourceUrl,
  targets,
  pending,
  preferred,
  hidden,
  order
}: {
  sourceService: string;
  sourceUrl: string;
  targets: ConvertResponse['targets'];
  pending: string[];
  preferred: string | null;
  hidden: string[];
  order: string[];
}): RowPlan {
  const plan: RowPlan = {
    rows: [{ id: sourceService, result: { status: 'ok', url: sourceUrl }, isSource: true }],
    notFound: [],
    failed: []
  };
  const byOrder = byServiceOrder(order);
  // Pending first: it names every target up front, so rows keep their place while answers arrive.
  const candidates = [...new Set([...pending, ...Object.keys(targets)])]
    .filter((id) => id !== sourceService && !hidden.includes(id))
    .sort((a, b) => Number(b === preferred) - Number(a === preferred) || byOrder(a, b));

  for (const id of candidates) {
    const result = targets[id] ?? null;
    if (result?.status === 'not_found') plan.notFound.push(id);
    else if (result?.status === 'error') plan.failed.push({ id, message: result.message ?? null });
    // The Open bar already carries an exact match of the preferred service.
    else if (id !== preferred || result?.status !== 'ok') {
      plan.rows.push({ id, result, isSource: false });
    }
  }
  return plan;
}
