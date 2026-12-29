/** Ids without a place in the order go last and keep the order they came in. */
export function byServiceOrder(order: string[]): (a: string, b: string) => number {
  const rank = new Map(order.map((id, i) => [id, i]));
  const place = (id: string) => rank.get(id) ?? order.length;
  return (a, b) => place(a) - place(b);
}
