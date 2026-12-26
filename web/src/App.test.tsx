import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { App } from './App';

function jsonResponse(status: number, body: unknown) {
  return Promise.resolve(
    new Response(JSON.stringify(body), {
      status,
      headers: { 'Content-Type': 'application/json' },
    })
  );
}

describe('App', () => {
  beforeEach(() => {
    window.localStorage?.clear();
    window.sessionStorage?.clear();
    vi.restoreAllMocks();
  });

  it('saves a card without storing PAN in browser storage', async () => {
    const pan = '4242424242424242';
    const card = {
      id: 'card_1',
      customer_id: 'cust_1',
      brand: 'visa',
      last4: '4242',
      exp_month: 12,
      exp_year: 2028,
      created_at: '2026-12-26T00:00:00Z',
    };
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockImplementationOnce(() => jsonResponse(200, { cards: [] }))
      .mockImplementationOnce(() => jsonResponse(201, card))
      .mockImplementationOnce(() => jsonResponse(200, { cards: [card] }));

    render(<App />);
    fireEvent.change(screen.getByLabelText(/card number/i), { target: { value: pan } });
    fireEvent.change(screen.getByLabelText(/cvc/i), { target: { value: '123' } });
    fireEvent.click(screen.getByRole('button', { name: /save card/i }));

    await waitFor(() => expect(screen.getByText(/saved visa/i)).toBeTruthy());
    expect(fetchMock).toHaveBeenCalledTimes(3);
    expect(JSON.stringify(window.localStorage ?? {})).not.toContain(pan);
    expect(JSON.stringify(window.sessionStorage ?? {})).not.toContain(pan);
    expect((screen.getByLabelText(/card number/i) as HTMLInputElement).value).toBe('');
  });

  it('shows duplicate card conflict message', async () => {
    vi.spyOn(globalThis, 'fetch')
      .mockImplementationOnce(() => jsonResponse(200, { cards: [] }))
      .mockImplementationOnce(() =>
        jsonResponse(409, {
          error: {
            code: 'card_duplicate',
            message: 'this card is already saved for the customer',
            existing_card_id: 'card_existing',
          },
        })
      );

    render(<App />);
    fireEvent.change(screen.getByLabelText(/card number/i), { target: { value: '4242424242424242' } });
    fireEvent.change(screen.getByLabelText(/cvc/i), { target: { value: '123' } });
    fireEvent.click(screen.getByRole('button', { name: /save card/i }));

    await waitFor(() => expect(screen.getByRole('status').textContent).toContain('card_duplicate'));
    expect(screen.getByRole('status').textContent).toContain('card_existing');
  });
});
