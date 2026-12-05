<script lang="ts">
	import { untrack } from 'svelte';
	import { Bot, Download, Ellipsis, GlobeLock, Pencil, Plus, Server, Trash2 } from '@lucide/svelte';
	import { api, notifyError, realtime, unwrap, type Schema } from '$lib/api';
	import SettingsSection from '$lib/components/shell/SettingsSection.svelte';
	import Badge, { type BadgeTone } from '$lib/components/ui/Badge.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import ConfirmDialog from '$lib/components/ui/ConfirmDialog.svelte';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu';
	import EmptyState from '$lib/components/ui/EmptyState.svelte';
	import RelativeTime from '$lib/components/ui/RelativeTime.svelte';
	import SkeletonList from '$lib/components/ui/SkeletonList.svelte';
	import { toast } from '$lib/components/ui/toast';
	import LoadError from '$lib/features/common/LoadError.svelte';
	import { useCommands } from '$lib/keyboard';
	import { app } from '$lib/stores/app.svelte';
	import { Resource } from '$lib/utils/resource.svelte';
	import TunnelDialog from './TunnelDialog.svelte';
	import {
		SERVER_STATE_LABEL,
		TUNNEL_KIND_LABEL,
		downloadTunnelConfig,
		listTunnels,
		type Tunnel,
		type TunnelServerState
	} from './tunnel';

	/**
	 * Settings → Integrations: the competition's tunnels. Everyone sees them (no secrets);
	 * owners and admins add, change, download and delete them, as the API allows.
	 */
	interface Props {
		competition: Schema<'Competition'>;
	}

	let { competition }: Props = $props();

	const tunnels = new Resource(() => listTunnels(competition.id));
	const archived = $derived(!!competition.archived_at);
	const canEdit = $derived(app.isAdmin && !archived);

	$effect(() => {
		void competition.id;
		untrack(() => {
			tunnels.clear();
			void tunnels.reload();
		});
	});

	// The server's state changes when a sync opens its tunnel; there is no tunnel event.
	$effect(() => {
		const id = competition.id;
		const refresh = () => void tunnels.reload({ silent: true });
		const offs = [
			realtime.on('sync.completed', (event) => {
				if (event.data.run.competition_id === id) refresh();
			}),
			realtime.onReconnect(refresh)
		];
		return () => offs.forEach((off) => off());
	});

	const STATE_TONE: Record<TunnelServerState, BadgeTone> = {
		idle: 'neutral',
		connecting: 'info',
		up: 'success',
		failed: 'danger'
	};

	// --- add, edit ------------------------------------------------------------------------
	let dialogOpen = $state(false);
	let editing = $state<Tunnel | null>(null);

	function openDialog(tunnel: Tunnel | null) {
		editing = tunnel;
		dialogOpen = true;
	}

	// --- download -------------------------------------------------------------------------
	async function download(tunnel: Tunnel) {
		try {
			const file = await downloadTunnelConfig(tunnel);
			toast.success(`Saved ${file}`, { description: 'It holds the secrets: keep it private.' });
		} catch (e) {
			notifyError(e, 'Could not download the config');
		}
	}

	// --- delete ---------------------------------------------------------------------------
	let deleteOpen = $state(false);
	let deleting = $state<Tunnel | null>(null);

	function askDelete(tunnel: Tunnel) {
		deleting = tunnel;
		deleteOpen = true;
	}

	const deleteDescription = $derived.by(() => {
		if (!deleting) return undefined;
		if (deleting.for_server)
			return 'The server closes its connection through it: a CTFd that answers only inside the VPN can’t be synced until another tunnel is the server’s.';
		if (deleting.supervisor)
			return `${deleting.supervisor.name} takes it down after its next check-in. The config is deleted.`;
		return 'The config is deleted.';
	});

	async function remove() {
		if (!deleting) return;
		const tunnel = deleting;
		try {
			await unwrap(
				api.DELETE('/tunnels/{tunnelId}', { params: { path: { tunnelId: tunnel.id } } })
			);
		} catch (e) {
			notifyError(e, 'Could not delete the tunnel');
			throw e;
		}
		toast.success(`Deleted ${tunnel.name}`);
		void tunnels.reload({ silent: true });
	}

	useCommands(() => [
		{
			id: 'integrations.tunnel.add',
			label: `Add tunnel to ${competition.name}`,
			group: 'Integrations',
			icon: GlobeLock,
			keywords: ['vpn', 'wireguard', 'openvpn', 'ssh', 'proxy', 'socks'],
			when: () => canEdit,
			run: () => openDialog(null)
		}
	]);
</script>

<SettingsSection
	title="Tunnels"
	description="VPNs, SSH jump hosts and proxies that reach the competition's network: for the server, to reach a CTFd that answers only inside the VPN, or for a supervisor's machine."
>
	{#if tunnels.loading && !tunnels.data}
		<SkeletonList rows={2} />
	{:else if tunnels.error && !tunnels.data}
		<LoadError
			error={tunnels.error}
			what="tunnels"
			size="sm"
			onRetry={() => void tunnels.reload()}
		/>
	{:else if tunnels.data?.length === 0}
		<EmptyState
			size="sm"
			icon={GlobeLock}
			title="No tunnels"
			description="Add one when the CTF puts its hosts or its CTFd behind a VPN, an SSH jump host or a proxy."
		>
			{#if canEdit}
				<Button size="sm" icon={Plus} onclick={() => openDialog(null)}>Add tunnel</Button>
			{/if}
		</EmptyState>
	{:else if tunnels.data}
		{#each tunnels.data as tunnel (tunnel.id)}
			{@const summary = tunnel.summary}
			{@const serverState = tunnel.server_state}
			<div class="flex items-start gap-3 border-b border-border px-4 py-3">
				<span
					class="grid size-8 shrink-0 place-items-center rounded-md border border-border bg-bg-subtle text-muted"
				>
					<GlobeLock class="size-4" />
				</span>
				<div class="flex min-w-0 flex-1 flex-col gap-1">
					<div class="flex min-w-0 items-center gap-2">
						<span class="truncate text-sm font-medium text-fg">{tunnel.name}</span>
						<Badge variant="outline">{TUNNEL_KIND_LABEL[tunnel.kind]}</Badge>
						{#if serverState}
							<Badge tone={STATE_TONE[serverState.state]} dot>
								{SERVER_STATE_LABEL[serverState.state]}
							</Badge>
							{#if serverState.since}
								<RelativeTime date={serverState.since} class="text-xs text-faint" />
							{:else if serverState.state === 'idle'}
								<span class="text-xs text-faint">until the next sync</span>
							{/if}
						{/if}
					</div>
					<div class="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-xs text-muted">
						<span class="font-mono">{summary.endpoint}</span>
						{#if summary.username}
							<span>User <span class="font-mono">{summary.username}</span></span>
						{/if}
						{#if summary.addresses.length}
							<span>Address <span class="font-mono">{summary.addresses.join(', ')}</span></span>
						{/if}
						{#if summary.routes.length}
							<span>Routes <span class="font-mono">{summary.routes.join(', ')}</span></span>
						{/if}
						{#if summary.dns.length}
							<span>DNS <span class="font-mono">{summary.dns.join(', ')}</span></span>
						{/if}
						{#if summary.host_key_fingerprint}
							<span class="min-w-0 truncate">
								Host key <span class="font-mono">{summary.host_key_fingerprint}</span>
							</span>
						{/if}
					</div>
					{#if summary.ignored.length}
						<p class="text-xs text-faint">
							Ignored: <span class="font-mono">{summary.ignored.join(', ')}</span>
						</p>
					{/if}
					{#if serverState?.state === 'failed' && serverState.error}
						<p class="font-mono text-xs break-words text-danger">{serverState.error}</p>
					{/if}
					{#if tunnel.notes}
						<p class="text-xs whitespace-pre-wrap text-fg">{tunnel.notes}</p>
					{/if}
				</div>
				<div class="flex shrink-0 items-center gap-2">
					{#if tunnel.for_server}
						<span class="flex items-center gap-1.5 text-xs text-fg">
							<Server class="size-3.5 text-faint" />
							Centrum server
						</span>
					{:else if tunnel.supervisor}
						<a
							href="/agents/{tunnel.supervisor.id}"
							class="flex max-w-40 items-center gap-1.5 text-xs text-fg hover:underline"
						>
							<Bot class="size-3.5 shrink-0 text-faint" />
							<span class="truncate">{tunnel.supervisor.name}</span>
						</a>
					{:else}
						<span class="text-xs text-faint">Not used</span>
					{/if}
					{#if app.isAdmin}
						<DropdownMenu.Root>
							<DropdownMenu.Trigger>
								{#snippet child({ props })}
									<Button
										{...props}
										variant="ghost"
										size="xs"
										icon={Ellipsis}
										aria-label="Actions for {tunnel.name}"
									/>
								{/snippet}
							</DropdownMenu.Trigger>
							<DropdownMenu.Content align="end" class="w-52">
								{#if canEdit}
									<DropdownMenu.Item icon={Pencil} onSelect={() => openDialog(tunnel)}>
										Edit tunnel
									</DropdownMenu.Item>
								{/if}
								<DropdownMenu.Item icon={Download} onSelect={() => void download(tunnel)}>
									Download config
								</DropdownMenu.Item>
								<DropdownMenu.Separator />
								<DropdownMenu.Item
									variant="danger"
									icon={Trash2}
									onSelect={() => askDelete(tunnel)}
								>
									Delete tunnel…
								</DropdownMenu.Item>
							</DropdownMenu.Content>
						</DropdownMenu.Root>
					{/if}
				</div>
			</div>
		{/each}
		<div class="flex items-center gap-2 px-4 py-3">
			<span class="flex-1 text-xs text-faint">
				{canEdit
					? 'One config works in one place at a time: the server or one supervisor’s machine.'
					: archived
						? 'The competition is archived: its tunnels are no longer handed to supervisors.'
						: 'Only owners and admins add, change and download tunnels.'}
			</span>
			{#if canEdit}
				<Button size="sm" icon={Plus} onclick={() => openDialog(null)}>Add tunnel</Button>
			{/if}
		</div>
	{/if}
</SettingsSection>

<TunnelDialog
	bind:open={dialogOpen}
	{competition}
	tunnel={editing}
	tunnels={tunnels.data ?? []}
	onSaved={() => void tunnels.reload({ silent: true })}
/>
<ConfirmDialog
	bind:open={deleteOpen}
	title="Delete {deleting?.name ?? 'tunnel'}?"
	description={deleteDescription}
	confirmLabel="Delete tunnel"
	variant="danger"
	onConfirm={remove}
/>
