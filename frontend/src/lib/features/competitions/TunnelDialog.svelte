<script lang="ts">
	import { untrack } from 'svelte';
	import { TriangleAlert } from '@lucide/svelte';
	import { ApiError, api, unwrap, type Schema } from '$lib/api';
	import Button from '$lib/components/ui/Button.svelte';
	import Dialog from '$lib/components/ui/Dialog.svelte';
	import Field from '$lib/components/ui/Field.svelte';
	import Input from '$lib/components/ui/Input.svelte';
	import Select, { type SelectOption } from '$lib/components/ui/Select.svelte';
	import Textarea from '$lib/components/ui/Textarea.svelte';
	import { toast } from '$lib/components/ui/toast';
	import { isSupervisor } from '$lib/features/agents/supervisors';
	import { app } from '$lib/stores/app.svelte';
	import { Resource } from '$lib/utils/resource.svelte';
	import { stripPrefix } from './integration';
	import TunnelFields from './TunnelFields.svelte';
	import {
		changesConfig,
		emptyTunnelConfigForm,
		fieldMessage,
		hasRequiredFields,
		noTunnelClears,
		toTunnelConfigInput,
		type Tunnel,
		type TunnelKind
	} from './tunnel';

	/**
	 * Add or change a tunnel: POST /competitions/{id}/tunnels or PATCH /tunnels/{id}. The config
	 * typed here is a secret: it lives in this dialog's state only while it is open.
	 */
	interface Props {
		open?: boolean;
		competition: Pick<Schema<'Competition'>, 'id' | 'provider_kind'>;
		/** The tunnel to change; `null` adds one. */
		tunnel: Tunnel | null;
		/** The competition's tunnels, to show which users are taken. */
		tunnels: Tunnel[];
		onSaved?: (tunnel: Tunnel) => void;
	}

	let { open = $bindable(false), competition, tunnel, tunnels, onSaved }: Props = $props();

	/** Who uses the tunnel: `none`, `server`, or a supervisor's ID (the "Used by" value). */
	function usageOf(t: Tunnel): string {
		if (t.for_server) return 'server';
		return t.supervisor?.id ?? 'none';
	}

	let name = $state('');
	let notes = $state('');
	let kind = $state<TunnelKind>('wireguard');
	let form = $state(emptyTunnelConfigForm());
	let clears = $state(noTunnelClears());
	let usage = $state('none');
	let busy = $state(false);
	let fieldErrors = $state<Record<string, string>>({});
	let formError = $state<string | null>(null);
	let providerError = $state<string | null>(null);

	/** The workspace's active supervisors, for "Used by". */
	const supervisors = new Resource(async () => {
		const list = await unwrap(api.GET('/agents'));
		return list.items.filter(isSupervisor);
	});

	// Seed on open; on close, drop everything typed, the config's secrets included.
	$effect(() => {
		const opened = open;
		untrack(() => {
			name = opened && tunnel ? tunnel.name : '';
			notes = opened && tunnel ? tunnel.notes : '';
			kind = tunnel?.kind ?? 'wireguard';
			form = emptyTunnelConfigForm();
			clears = noTunnelClears();
			usage = tunnel ? usageOf(tunnel) : 'none';
			fieldErrors = {};
			formError = null;
			providerError = null;
			if (opened) void supervisors.reload({ silent: !!supervisors.data });
		});
	});

	const usageOptions = $derived.by(() => {
		const others = tunnels.filter((t) => t.id !== tunnel?.id);
		const server = others.find((t) => t.for_server);
		const manual = competition.provider_kind === 'manual';
		const options: SelectOption[] = [
			{
				value: 'none',
				label: 'Not used',
				description: 'Kept here; download it to connect a machine by hand'
			},
			{
				value: 'server',
				label: 'Centrum server',
				description: manual
					? 'A manual competition has no CTFd to reach'
					: server
						? `${server.name} is the server’s`
						: 'Reaches the CTFd through it',
				disabled: manual || !!server
			}
		];
		const list = supervisors.data ?? [];
		for (const s of list) {
			const taken = others.find((t) => t.supervisor?.id === s.id);
			options.push({
				value: s.id,
				label: s.name,
				description: taken
					? `Has ${taken.name} for this competition`
					: s.owner.id === app.user?.id
						? 'Your supervisor'
						: `Supervisor of ${s.owner.display_name}`,
				disabled: !!taken
			});
		}
		// The current supervisor while the list loads (or if it is no longer active).
		const current = tunnel?.supervisor;
		if (current && !list.some((s) => s.id === current.id))
			options.push({ value: current.id, label: current.name, description: 'Supervisor' });
		return options;
	});

	const configChanged = $derived(changesConfig(kind, form, clears));
	const usageChanged = $derived(!tunnel || usage !== usageOf(tunnel));
	/** The server checks the connection through it before saving (`updateTunnel`'s rule). */
	const verifies = $derived(usage === 'server' && (!tunnel || configChanged || usageChanged));
	const canSubmit = $derived(!!name.trim() && (!!tunnel || hasRequiredFields(kind, form)));
	const configErrors = $derived(stripPrefix(fieldErrors, 'config.'));
	const usageError = $derived(
		fieldMessage(fieldErrors.supervisor_id, 'The supervisor') ??
			fieldMessage(fieldErrors.for_server, 'The server')
	);

	function userFields(): { for_server: boolean; supervisor_id: string | null } {
		if (usage === 'none') return { for_server: false, supervisor_id: null };
		if (usage === 'server') return { for_server: true, supervisor_id: null };
		return { for_server: false, supervisor_id: usage };
	}

	async function save(): Promise<Tunnel> {
		if (tunnel)
			return unwrap(
				api.PATCH('/tunnels/{tunnelId}', {
					params: { path: { tunnelId: tunnel.id } },
					body: {
						name: name.trim(),
						notes: notes.trim(),
						...(configChanged ? { config: toTunnelConfigInput(kind, form, clears) } : {}),
						...(usageChanged ? userFields() : {})
					}
				})
			);
		return unwrap(
			api.POST('/competitions/{competitionId}/tunnels', {
				params: { path: { competitionId: competition.id } },
				body: {
					name: name.trim(),
					kind,
					notes: notes.trim(),
					config: toTunnelConfigInput(kind, form),
					...userFields()
				}
			})
		);
	}

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		if (!canSubmit || busy) return;
		busy = true;
		fieldErrors = {};
		formError = null;
		providerError = null;
		const verified = verifies;
		try {
			const saved = await save();
			open = false;
			toast.success(tunnel ? `Saved ${saved.name}` : `Added ${saved.name}`, {
				description: verified ? 'Centrum reached the CTFd through it.' : undefined
			});
			onSaved?.(saved);
		} catch (e) {
			if (!(e instanceof ApiError)) formError = 'Could not save the tunnel';
			else if (e.is('provider-error')) providerError = e.message;
			else if (e.is('validation')) {
				fieldErrors = e.fieldErrors;
				// `config` alone: the stored config can't be decrypted, so it must be entered again.
				if (e.fieldErrors.config)
					formError =
						'The stored config can’t be decrypted (CENTRUM_SECRET_KEY changed): enter it again.';
			} else formError = e.message;
		} finally {
			busy = false;
		}
	}
</script>

<Dialog
	bind:open
	title={tunnel ? `Edit ${tunnel.name}` : 'Add tunnel'}
	description="A VPN, SSH jump host or proxy that reaches the competition's network. The config is stored encrypted: members see its name, kind, endpoint and notes, never its secrets."
	size="lg"
	dismissible={!busy}
>
	<form id="tunnel-form" class="flex flex-col gap-4" onsubmit={submit} novalidate>
		<Field label="Name" for="tunnel-name" error={fieldMessage(fieldErrors.name, 'Name')}>
			<Input
				id="tunnel-name"
				bind:value={name}
				placeholder="Organizer VPN"
				maxlength={100}
				autocomplete="off"
				invalid={!!fieldErrors.name}
				disabled={busy}
			/>
		</Field>

		<TunnelFields
			bind:kind
			bind:form
			bind:clears
			stored={tunnel?.summary ?? null}
			errors={configErrors}
			disabled={busy}
			idPrefix="tunnel"
		/>

		<Field
			label="Used by"
			for="tunnel-usage"
			error={usageError}
			hint="One config works in one place at a time: the server or one supervisor's machine, never both. To use the VPN in two places, add a second config."
		>
			<Select
				id="tunnel-usage"
				options={usageOptions}
				value={usage}
				onValueChange={(v) => (usage = v)}
				disabled={busy}
				class="w-full"
			/>
			{#if supervisors.error}
				<p class="text-xs text-danger">
					Could not load the supervisors: close the dialog and open it again to retry.
				</p>
			{/if}
		</Field>

		<Field
			label="Notes"
			for="tunnel-notes"
			optional
			error={fieldMessage(fieldErrors.notes, 'Notes')}
			hint="Supervisors see them too, e.g. which challenges need the VPN."
		>
			<Textarea
				id="tunnel-notes"
				bind:value={notes}
				minRows={2}
				maxRows={6}
				maxlength={4000}
				invalid={!!fieldErrors.notes}
				disabled={busy}
			/>
		</Field>

		{#if providerError}
			<div
				role="alert"
				class="flex items-start gap-2.5 rounded-md border border-danger/30 bg-danger/6 px-3 py-2.5"
			>
				<TriangleAlert class="mt-0.5 size-4 shrink-0 text-danger" />
				<div class="flex min-w-0 flex-col gap-0.5">
					<span class="text-sm font-medium text-fg">Could not connect through the tunnel</span>
					<span class="text-xs break-words text-muted">{providerError}</span>
				</div>
			</div>
		{/if}
		{#if formError}<p role="alert" class="text-xs text-danger">{formError}</p>{/if}
	</form>
	{#snippet footer()}
		<p class="mr-auto text-xs text-muted">
			{#if verifies}
				{busy
					? 'Connecting through the tunnel…'
					: 'Centrum checks the connection through it before saving.'}
			{/if}
		</p>
		<Button variant="ghost" disabled={busy} onclick={() => (open = false)}>Cancel</Button>
		<Button type="submit" form="tunnel-form" variant="primary" loading={busy} disabled={!canSubmit}>
			{tunnel ? 'Save changes' : 'Add tunnel'}
		</Button>
	{/snippet}
</Dialog>
