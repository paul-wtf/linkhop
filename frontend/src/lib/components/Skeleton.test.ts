import { describe, expect, it } from 'vitest';
import { render } from '@testing-library/svelte';
import Skeleton from './Skeleton.svelte';

describe('Skeleton', () => {
  it('names the sky part as a busy status', () => {
    const { getByRole } = render(Skeleton, { props: { part: 'sky' } });
    expect(getByRole('status', { name: 'Lädt …' })).toHaveAttribute('aria-busy', 'true');
  });

  it('hides the four bars of the ground part from assistive technology', () => {
    const { container, queryByRole } = render(Skeleton, { props: { part: 'ground' } });
    expect(container.querySelectorAll('[aria-hidden="true"] .bar')).toHaveLength(4);
    expect(queryByRole('status')).toBeNull();
  });
});
