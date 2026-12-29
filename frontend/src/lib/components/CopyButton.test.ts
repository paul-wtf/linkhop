import { describe, expect, it, vi } from 'vitest';
import { render, fireEvent } from '@testing-library/svelte';
import CopyButton from './CopyButton.svelte';

function mockClipboard(writeText = vi.fn().mockResolvedValue(undefined)) {
  Object.defineProperty(navigator, 'clipboard', {
    value: { writeText },
    configurable: true,
    writable: true
  });
}

const props = { value: 'https://tidal/track/2', label: 'Tidal-Link kopieren' };

describe('CopyButton', () => {
  it('copies the value and says so in its name', async () => {
    mockClipboard();
    const { getByRole, findByRole } = render(CopyButton, { props });
    await fireEvent.click(getByRole('button', { name: 'Tidal-Link kopieren' }));
    expect(navigator.clipboard.writeText).toHaveBeenCalledWith('https://tidal/track/2');
    expect(await findByRole('button', { name: 'Kopiert' })).toBeInTheDocument();
  });

  it('reports a copy that failed', async () => {
    mockClipboard(vi.fn().mockRejectedValue(new Error('denied')));
    const { getByRole, findByRole } = render(CopyButton, { props });
    await fireEvent.click(getByRole('button', { name: 'Tidal-Link kopieren' }));
    expect(await findByRole('button', { name: 'Fehlgeschlagen' })).toBeInTheDocument();
  });
});
