import { describe, expect, it } from 'vitest';
import { render } from '@testing-library/svelte';
import Skeleton from './Skeleton.svelte';

describe('Skeleton', () => {
  it('announces the loading in the sky', () => {
    const { getByRole } = render(Skeleton, { props: { part: 'sky' } });
    expect(getByRole('status', { name: 'Lädt …' })).toHaveAttribute('aria-busy', 'true');
  });

  it('draws four decorative row bars on the ground', () => {
    const { container, queryByRole } = render(Skeleton, { props: { part: 'ground' } });
    expect(container.querySelectorAll('[aria-hidden="true"] .bar')).toHaveLength(4);
    expect(queryByRole('status')).toBeNull();
  });
});
