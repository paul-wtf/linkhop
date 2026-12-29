import { describe, expect, it } from 'vitest';
import { render } from '@testing-library/svelte';
import { createRawSnippet } from 'svelte';
import Scene from './Scene.svelte';

const text = (value: string) => createRawSnippet(() => ({ render: () => `<p>${value}</p>` }));

describe('Scene', () => {
  it('puts sky and ground content into their sections', () => {
    const { container } = render(Scene, {
      props: { variant: 'result', sky: text('above'), ground: text('below') }
    });
    expect(container.querySelector('.scene')).toHaveAttribute('data-variant', 'result');
    expect(container.querySelector('.sky .column')).toHaveTextContent('above');
    expect(container.querySelector('.ground .column')).toHaveTextContent('below');
  });

  it('draws the ridges as decoration only', () => {
    const { container } = render(Scene);
    expect(container.querySelector('.scene')).toHaveAttribute('data-variant', 'plain');
    expect(container.querySelector('.ridge-clip')).toHaveAttribute('aria-hidden', 'true');
    expect(container.querySelectorAll('.ridge-clip path.ridge')).toHaveLength(4);
  });
});
