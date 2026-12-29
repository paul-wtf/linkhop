import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render, fireEvent } from '@testing-library/svelte';
import ServiceRow from './ServiceRow.svelte';
import { useDeepLinks } from '#lib/stores/preferences.ts';

const ok = { status: 'ok' as const, url: 'https://tidal/track/2' };
const low = {
  status: 'ok_low' as const,
  url: 'https://tidal/track/9',
  title: 'Nightcall (Live)',
  artists: ['Kavinsky'],
  alternatives: [
    { status: 'ok_low' as const, url: 'https://tidal/track/10', title: 'Nightcall (Edit)', artists: ['Kavinsky'], confidence: 0.61 },
    { status: 'ok_low' as const, url: 'https://tidal/track/11', title: 'Nightcall (Remix)', artists: ['Kavinsky'], confidence: 0.4 }
  ]
};
const props = { serviceId: 'tidal', displayName: 'Tidal' };

describe('ServiceRow', () => {
  beforeEach(() => {
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText: vi.fn().mockResolvedValue(undefined) },
      configurable: true,
      writable: true
    });
  });

  afterEach(() => useDeepLinks.set(false));

  it('links the name to the service and hides the address', () => {
    const { container, queryByText, getByRole } = render(ServiceRow, {
      props: { ...props, result: ok }
    });
    const link = container.querySelector('a.link');
    expect(link).toHaveAttribute('href', 'https://tidal/track/2');
    expect(link).toHaveAttribute('target', '_blank');
    expect(link).toHaveTextContent('Tidal');
    expect(queryByText('https://tidal/track/2')).toBeNull();
    expect(getByRole('button', { name: 'Tidal-Link kopieren' })).toBeInTheDocument();
    expect(container.firstElementChild).toHaveAttribute('data-service-id', 'tidal');
    expect(container.firstElementChild).not.toHaveAttribute('aria-busy');
  });

  it('opens the app when deep links are on, but copies the web address', async () => {
    useDeepLinks.set(true);
    const { getByRole } = render(ServiceRow, { props: { ...props, result: ok } });
    expect(getByRole('link')).toHaveAttribute('href', 'tidal://track/2');
    await fireEvent.click(getByRole('button', { name: 'Tidal-Link kopieren' }));
    expect(navigator.clipboard.writeText).toHaveBeenCalledWith('https://tidal/track/2');
  });

  it('marks the source and the preferred service', () => {
    const source = render(ServiceRow, { props: { ...props, result: ok, isSource: true } });
    expect(source.getByRole('link')).toHaveTextContent('quelle');
    source.unmount();
    const mine = render(ServiceRow, { props: { ...props, result: ok, isPreferred: true } });
    expect(mine.getByRole('link')).toHaveTextContent('mein dienst');
  });

  it('draws the logo in the brand colour', () => {
    const { container } = render(ServiceRow, { props: { ...props, result: ok } });
    const icon = container.querySelector('svg.service-icon');
    expect(icon).toHaveStyle({ color: 'rgb(37, 209, 218)' });
    expect(icon).toHaveAttribute('width', '20');
    expect(icon).toHaveAttribute('height', '20');
  });

  it('draws no logo for a service it does not know', () => {
    const { container } = render(ServiceRow, {
      props: { serviceId: 'unknown_service', displayName: 'Unknown', result: ok }
    });
    expect(container.querySelector('svg.service-icon')).toBeNull();
  });

  it('names the matched title for an inexact match', () => {
    const { getByText } = render(ServiceRow, { props: { ...props, result: low } });
    expect(getByText('Nightcall (Live) · Kavinsky')).toHaveAttribute('title', 'Ungenaue Übereinstimmung');
  });

  it('still marks an inexact match that has no title', () => {
    const { getByText } = render(ServiceRow, {
      props: { ...props, result: { status: 'ok_low', url: 'https://tidal/track/9' } }
    });
    expect(getByText('Ungenaue Übereinstimmung')).toBeInTheDocument();
  });

  it('lets the user pick another match', async () => {
    const { getByRole, getAllByRole, queryByRole } = render(ServiceRow, {
      props: { ...props, result: low }
    });
    const toggle = getByRole('button', { name: '2 weitere' });
    expect(toggle).toHaveAttribute('aria-expanded', 'false');

    await fireEvent.click(toggle);
    expect(getByRole('menu', { name: 'Andere Treffer' })).toBeInTheDocument();
    expect(getAllByRole('menuitemradio')).toHaveLength(3);
    await fireEvent.click(getByRole('menuitemradio', { name: /Nightcall \(Edit\)/ }));

    expect(queryByRole('menu')).toBeNull();
    expect(toggle).toHaveFocus();
    expect(getByRole('link')).toHaveAttribute('href', 'https://tidal/track/10');
    await fireEvent.click(getByRole('button', { name: 'Tidal-Link kopieren' }));
    expect(navigator.clipboard.writeText).toHaveBeenCalledWith('https://tidal/track/10');
  });

  it.each([
    ['the toggle', () => document.activeElement!],
    ['an entry', () => document.querySelectorAll('[role="menuitemradio"]')[1]]
  ])('closes the menu with Escape on %s and keeps the match', async (_name, target) => {
    const { getByRole, queryByRole } = render(ServiceRow, { props: { ...props, result: low } });
    const toggle = getByRole('button', { name: '2 weitere' });
    toggle.focus();
    await fireEvent.click(toggle);
    await fireEvent.keyDown(target(), { key: 'Escape' });
    expect(queryByRole('menu')).toBeNull();
    expect(toggle).toHaveFocus();
    expect(getByRole('link')).toHaveAttribute('href', 'https://tidal/track/9');
  });

  it('keeps a picked match when the same answer arrives again', async () => {
    const { getByRole, getAllByRole, rerender } = render(ServiceRow, {
      props: { ...props, result: low }
    });
    await fireEvent.click(getByRole('button', { name: '2 weitere' }));
    await fireEvent.click(getAllByRole('menuitemradio')[1]);
    await rerender({ result: { ...low } });
    expect(getByRole('link')).toHaveAttribute('href', 'https://tidal/track/10');
  });

  it('keeps a picked match when the alternatives change their order', async () => {
    const { getByRole, getAllByRole, rerender } = render(ServiceRow, {
      props: { ...props, result: low }
    });
    await fireEvent.click(getByRole('button', { name: '2 weitere' }));
    await fireEvent.click(getAllByRole('menuitemradio')[1]);
    await rerender({ result: { ...low, alternatives: low.alternatives.toReversed() } });
    expect(getByRole('link')).toHaveAttribute('href', 'https://tidal/track/10');
  });

  it('falls back to the first match when the picked one is gone', async () => {
    const { getByRole, getAllByRole, rerender } = render(ServiceRow, {
      props: { ...props, result: low }
    });
    await fireEvent.click(getByRole('button', { name: '2 weitere' }));
    await fireEvent.click(getAllByRole('menuitemradio')[1]);
    await rerender({ result: { ...low, alternatives: [low.alternatives[1]] } });
    expect(getByRole('link')).toHaveAttribute('href', 'https://tidal/track/9');
  });

  it('forgets the pick and closes the menu for a new result', async () => {
    const { getByRole, getAllByRole, queryByRole, rerender } = render(ServiceRow, {
      props: { ...props, result: low }
    });
    const toggle = getByRole('button', { name: '2 weitere' });
    await fireEvent.click(toggle);
    await fireEvent.click(getAllByRole('menuitemradio')[1]);
    await fireEvent.click(toggle);
    await rerender({ result: { ...low, url: 'https://tidal/track/12' } });
    expect(queryByRole('menu')).toBeNull();
    expect(getByRole('link')).toHaveAttribute('href', 'https://tidal/track/12');
  });

  it('offers no other matches without alternatives', () => {
    const { queryByRole } = render(ServiceRow, {
      props: { ...props, result: { ...low, alternatives: undefined } }
    });
    expect(queryByRole('button', { name: /weitere/ })).toBeNull();
  });

  it('prints no title for an exact match', () => {
    const { queryByText } = render(ServiceRow, {
      props: { ...props, result: { ...ok, title: 'Nightcall' } }
    });
    expect(queryByText(/Nightcall/)).toBeNull();
  });

  it('waits for a service that has not answered', () => {
    const { container, getByText, queryByRole } = render(ServiceRow, {
      props: { ...props, result: null }
    });
    expect(container.firstElementChild).toHaveAttribute('aria-busy', 'true');
    expect(getByText('Tidal')).toBeInTheDocument();
    expect(queryByRole('link')).toBeNull();
    expect(queryByRole('button')).toBeNull();
  });
});
