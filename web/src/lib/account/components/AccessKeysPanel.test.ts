import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import AccessKeysPanel from './AccessKeysPanel.svelte';
import { CREATE_ACCESS_KEY_MUTATION, REVOKE_ACCESS_KEY_MUTATION } from '$lib/account/queries';

const CLIENT_KEY = '$$_urql';

const existingKey = {
	id: 'key000000000000000000001',
	prefix: 'drb_ak_AAAAAA',
	name: 'laptop',
	createdAt: '2026-12-01T10:00:00Z',
	expiresAt: null,
	lastUsedAt: null
};

function clientWith(keys: (typeof existingKey)[], mutation = vi.fn()) {
	const query = vi.fn(() => ({
		toPromise: () => Promise.resolve({ data: { account: { accessKeys: keys } } })
	}));
	return { query, mutation };
}

function mount(client: { query: unknown; mutation: unknown }) {
	render(AccessKeysPanel, { context: new Map([[CLIENT_KEY, client as never]]) });
}

afterEach(cleanup);

describe('AccessKeysPanel', () => {
	it('renders existing keys and no one-time token notice', async () => {
		const client = clientWith([existingKey]);
		mount(client);
		expect(await screen.findByTestId(`access-key-row-${existingKey.id}`)).toBeInTheDocument();
		expect(screen.getByText('laptop')).toBeInTheDocument();
		expect(screen.getByText(/drb_ak_AAAAAA/)).toBeInTheDocument();
		const row = screen.getByTestId(`access-key-row-${existingKey.id}`);
		expect(row).toHaveTextContent(/Expires Never/);
		expect(row).toHaveTextContent(/Last used Never/);
		expect(screen.queryByTestId('new-access-key')).toBeNull();
	});

	it('shows the new raw token once after creating a key with an expiry', async () => {
		const created = {
			accessKey: { ...existingKey, id: 'key000000000000000000002', name: 'cli' },
			token: 'drb_ak_cli-secret'
		};
		const mutation = vi.fn(() => ({
			toPromise: () => Promise.resolve({ data: { account: { createAccessKey: created } } })
		}));
		const client = clientWith([], mutation);
		mount(client);
		expect(await screen.findByText('No access keys')).toBeInTheDocument();

		await fireEvent.input(screen.getByTestId('access-key-name'), { target: { value: ' cli ' } });
		await fireEvent.input(screen.getByTestId('access-key-expires'), { target: { value: '2026-12-20T10:30' } });
		await fireEvent.submit(screen.getByTestId('create-access-key-form'));

		await waitFor(() => expect(mutation).toHaveBeenCalledTimes(1));
		const [doc, vars] = mutation.mock.calls[0] as unknown as [string, { name: string; expiresAt: string | null }];
		expect(doc).toBe(CREATE_ACCESS_KEY_MUTATION);
		expect(vars.name).toBe('cli');
		expect(vars.expiresAt).toBe(new Date('2026-12-20T10:30').toISOString());

		expect(await screen.findByTestId('new-access-key-token')).toHaveTextContent('drb_ak_cli-secret');
		expect(screen.getByText(/will not be shown again/i)).toBeInTheDocument();
		expect(screen.getByTestId(`access-key-row-${created.accessKey.id}`)).toBeInTheDocument();
	});

	it('creates a non-expiring key with null expiresAt', async () => {
		const created = {
			accessKey: { ...existingKey, id: 'key000000000000000000003', name: 'ci' },
			token: 'drb_ak_ci-secret'
		};
		const mutation = vi.fn(() => ({
			toPromise: () => Promise.resolve({ data: { account: { createAccessKey: created } } })
		}));
		mount(clientWith([], mutation));
		expect(await screen.findByText('No access keys')).toBeInTheDocument();
		await fireEvent.input(screen.getByTestId('access-key-name'), { target: { value: 'ci' } });
		await fireEvent.submit(screen.getByTestId('create-access-key-form'));

		await waitFor(() => expect(mutation).toHaveBeenCalledTimes(1));
		const [, vars] = mutation.mock.calls[0] as unknown as [string, { name: string; expiresAt: string | null }];
		expect(vars).toEqual({ name: 'ci', expiresAt: null });
	});

	it('requires confirmation to revoke and removes the key', async () => {
		const mutation = vi.fn(() => ({
			toPromise: () => Promise.resolve({ data: { account: { revokeAccessKey: true } } })
		}));
		mount(clientWith([existingKey], mutation));
		expect(await screen.findByTestId(`access-key-row-${existingKey.id}`)).toBeInTheDocument();

		await fireEvent.click(screen.getByRole('button', { name: 'Revoke laptop' }));
		const group = screen.getByRole('group', { name: 'Confirm revoke laptop' });
		expect(group).toHaveTextContent(/start failing immediately/i);
		await fireEvent.click(screen.getByRole('button', { name: 'Revoke key' }));

		await waitFor(() => expect(mutation).toHaveBeenCalledTimes(1));
		const [doc, vars] = mutation.mock.calls[0] as unknown as [string, { id: string }];
		expect(doc).toBe(REVOKE_ACCESS_KEY_MUTATION);
		expect(vars).toEqual({ id: existingKey.id });
		await waitFor(() => expect(screen.queryByTestId(`access-key-row-${existingKey.id}`)).toBeNull());
	});

	it('shows an error and keeps the row when revoke fails', async () => {
		const mutation = vi.fn(() => ({
			toPromise: () => Promise.resolve({ error: { graphQLErrors: [{ message: 'server exploded', extensions: { code: 'INTERNAL' } }] } })
		}));
		mount(clientWith([existingKey], mutation));
		expect(await screen.findByTestId(`access-key-row-${existingKey.id}`)).toBeInTheDocument();

		await fireEvent.click(screen.getByRole('button', { name: 'Revoke laptop' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Revoke key' }));

		expect(await screen.findByTestId('revoke-key-error')).toHaveTextContent('server exploded');
		expect(screen.getByTestId(`access-key-row-${existingKey.id}`)).toBeInTheDocument();
	});
});
