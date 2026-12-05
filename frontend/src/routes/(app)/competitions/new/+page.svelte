<script lang="ts">
	import { goto } from '$app/navigation';
	import { Check, Hand, PlugZap, Trophy } from '@lucide/svelte';
	import { ApiError, api, unwrap, type Schema } from '$lib/api';
	import Page from '$lib/components/shell/Page.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import Field from '$lib/components/ui/Field.svelte';
	import Input from '$lib/components/ui/Input.svelte';
	import Switch from '$lib/components/ui/Switch.svelte';
	import Textarea from '$lib/components/ui/Textarea.svelte';
	import { toast } from '$lib/components/ui/toast';
	import ImportProgress from '$lib/features/competitions/ImportProgress.svelte';
	import IntegrationFields from '$lib/features/competitions/IntegrationFields.svelte';
	import TunnelFields from '$lib/features/competitions/TunnelFields.svelte';
	import {
		emptyIntegrationForm,
		hasNewCredentials,
		hostOf,
		stripPrefix,
		toIntegrationInput
	} from '$lib/features/competitions/integration';
	import {
		emptyTunnelConfigForm,
		fieldMessage,
		hasRequiredFields,
		toTunnelConfigInput,
		type TunnelKind
	} from '$lib/features/competitions/tunnel';
	import { useCommands } from '$lib/keyboard';
	import { app } from '$lib/stores/app.svelte';
	import { cn } from '$lib/utils';

	type Provider = Schema<'ProviderKind'>;

	let provider = $state<Provider>('ctfd');
	let name = $state('');
	let description = $state('');
	let startsAt = $state('');
	let endsAt = $state('');
	let integration = $state(emptyIntegrationForm());
	let syncEnabled = $state(true);
	let syncInterval = $state<number | null>(app.info?.default_sync_interval_seconds ?? 60);
	let advancedOpen = $state(false);
	/** A server tunnel created with the competition (`CreateCompetitionRequest.tunnel`). */
	let tunnelOn = $state(false);
	let tunnelName = $state('');
	let tunnelKind = $state<TunnelKind>('wireguard');
	let tunnelForm = $state(emptyTunnelConfigForm());

	let busy = $state(false);
	let errors = $state<Record<string, string>>({});
	let providerError = $state<string | null>(null);
	let formError = $state<string | null>(null);
	let created = $state<Schema<'Competition'> | null>(null);

	const providers: { value: Provider; title: string; description: string; icon: typeof PlugZap }[] =
		[
			{
				value: 'ctfd',
				title: 'CTFd',
				description: 'Import challenges, files and solves; keep them in sync.',
				icon: PlugZap
			},
			{
				value: 'manual',
				title: 'Manual',
				description: 'Create challenges yourself: practice, unsupported platforms.',
				icon: Hand
			}
		];

	const credentialsReady = $derived(
		integration.auth_mode === 'none' || hasNewCredentials(integration)
	);
	const tunnelReady = $derived(
		!tunnelOn || (!!tunnelName.trim() && hasRequiredFields(tunnelKind, tunnelForm))
	);
	const canSubmit = $derived(
		!!name.trim() &&
			(provider === 'manual' || (!!integration.base_url.trim() && credentialsReady && tunnelReady))
	);
	/** The tunnel's field errors: `name`, `kind`, and the config's (`conf`, `url`…). */
	const tunnelErrors = $derived({
		...stripPrefix(errors, 'tunnel.'),
		...stripPrefix(errors, 'tunnel.config.')
	});

	function iso(local: string): string | null {
		if (!local) return null;
		const date = new Date(local);
		return Number.isNaN(date.getTime()) ? null : date.toISOString();
	}

	async function submit(event?: SubmitEvent) {
		event?.preventDefault();
		if (!canSubmit || busy || !app.teamId) return;
		busy = true;
		errors = {};
		providerError = null;
		formError = null;
		try {
			const competition = await unwrap(
				api.POST('/competitions', {
					body: {
						name: name.trim(),
						description: description.trim() || undefined,
						provider_kind: provider,
						starts_at: iso(startsAt),
						ends_at: iso(endsAt),
						...(provider === 'ctfd'
							? {
									sync_enabled: syncEnabled,
									sync_interval_seconds: syncInterval ?? undefined,
									integration: toIntegrationInput(integration, 'form'),
									tunnel: tunnelOn
										? {
												name: tunnelName.trim(),
												kind: tunnelKind,
												config: toTunnelConfigInput(tunnelKind, tunnelForm)
											}
										: undefined
								}
							: { sync_enabled: false })
					}
				})
			);
			tunnelForm = emptyTunnelConfigForm(); // a secret: not kept once sent
			await app.refreshCompetitions();
			app.patchCompetition(competition);
			app.selectCompetition(competition.id);
			if (provider === 'manual') {
				toast.success(`Created ${competition.name}`);
				await goto(`/competitions/${competition.id}/challenges`);
			} else {
				created = competition;
			}
		} catch (e) {
			if (!(e instanceof ApiError)) formError = 'Could not create the competition';
			else if (e.is('provider-error')) providerError = e.message;
			else if (e.is('validation')) {
				const all = e.fieldErrors;
				errors = { ...all, ...stripPrefix(all, 'integration.') };
				if (all['integration'] || all['integration.credentials'])
					errors['credentials'] = all['integration.credentials'] ?? all['integration'] ?? '';
				// The tunnel's fields are in the Advanced panel.
				if (Object.keys(all).some((key) => key.startsWith('tunnel.'))) advancedOpen = true;
			} else formError = e.message;
		} finally {
			busy = false;
		}
	}

	useCommands(() => [
		{
			id: 'competition.new.submit',
			label: provider === 'ctfd' ? 'Connect and import' : 'Create competition',
			group: 'New competition',
			icon: Check,
			shortcut: 'mod+enter',
			bindShortcut: false,
			when: () => canSubmit && !created,
			priority: 10,
			run: () => submit()
		}
	]);

	function onKeydown(event: KeyboardEvent) {
		if ((event.metaKey || event.ctrlKey) && event.key === 'Enter' && !created) {
			event.preventDefault();
			void submit();
		}
	}
</script>

<Page
	title="New competition"
	breadcrumbs={[
		{ label: 'Competitions', href: '/competitions', icon: Trophy },
		{ label: created ? created.name : 'New competition' }
	]}
>
	<div class="mx-auto flex w-full max-w-2xl flex-col gap-8 px-8 pt-10 pb-16">
		{#if created}
			<div class="flex flex-col gap-1">
				<h1 class="text-2xl font-semibold tracking-[-0.018em] text-fg">{created.name}</h1>
				<p class="text-sm text-muted">Connected to {hostOf(created.integration?.base_url)}.</p>
			</div>
			<ImportProgress competition={created} />
		{:else}
			<div class="flex flex-col gap-1">
				<h1 class="text-2xl font-semibold tracking-[-0.018em] text-fg">New competition</h1>
				<p class="text-sm text-muted">
					Connect a CTFd instance to import challenges automatically, or manage them in Centrum.
				</p>
			</div>

			<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
			<form class="flex flex-col gap-8" onsubmit={submit} onkeydown={onKeydown} novalidate>
				<div role="radiogroup" aria-label="Provider" class="grid grid-cols-1 gap-3 sm:grid-cols-2">
					{#each providers as option (option.value)}
						{@const selected = provider === option.value}
						<button
							type="button"
							role="radio"
							aria-checked={selected}
							onclick={() => (provider = option.value)}
							class={cn(
								'relative flex items-start gap-3 rounded-lg border px-3.5 py-3 text-left transition-[border-color,box-shadow] duration-100 outline-none focus-visible:ring-3 focus-visible:ring-accent-subtle',
								selected
									? 'border-accent bg-accent-subtle/40 shadow-xs'
									: 'border-border hover:border-border-strong'
							)}
						>
							<span
								class={cn(
									'grid size-8 shrink-0 place-items-center rounded-md border',
									selected
										? 'border-accent/40 bg-bg text-accent-text'
										: 'border-border bg-bg-subtle text-muted'
								)}
							>
								<option.icon class="size-4" />
							</span>
							<span class="flex min-w-0 flex-col gap-0.5">
								<span class="text-sm font-medium text-fg">{option.title}</span>
								<span class="text-xs text-muted">{option.description}</span>
							</span>
							<span
								class={cn(
									'absolute top-3 right-3 grid size-4 place-items-center rounded-full border',
									selected ? 'border-accent bg-accent text-accent-fg' : 'border-control-border'
								)}
							>
								{#if selected}<Check class="size-2.5" strokeWidth={3} />{/if}
							</span>
						</button>
					{/each}
				</div>

				<section class="flex flex-col gap-4">
					<h2 class="text-xs font-medium text-faint">Competition</h2>
					<Field label="Name" for="competition-name" error={errors['name']}>
						<Input
							id="competition-name"
							bind:value={name}
							placeholder="Harbor Lights CTF 2026"
							maxlength={200}
							invalid={!!errors['name']}
						/>
					</Field>
					<Field
						label="Description"
						for="competition-description"
						optional
						error={errors['description']}
					>
						<Textarea
							id="competition-description"
							bind:value={description}
							minRows={2}
							maxRows={6}
							placeholder="Flag format, rules, team notes…"
						/>
					</Field>
					<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
						<Field label="Starts" for="competition-starts" optional error={errors['starts_at']}>
							<Input id="competition-starts" type="datetime-local" bind:value={startsAt} />
						</Field>
						<Field label="Ends" for="competition-ends" optional error={errors['ends_at']}>
							<Input id="competition-ends" type="datetime-local" bind:value={endsAt} />
						</Field>
					</div>
				</section>

				{#if provider === 'ctfd'}
					<section class="flex flex-col gap-4">
						<h2 class="text-xs font-medium text-faint">Connection</h2>
						<IntegrationFields
							bind:form={integration}
							bind:advancedOpen
							{errors}
							{providerError}
							disabled={busy}
							idPrefix="new"
						>
							{#snippet advanced()}
								<div class="flex items-start gap-4">
									<div class="flex min-w-0 flex-1 flex-col gap-0.5">
										<label for="new-tunnel" class="text-xs font-medium text-fg">
											Reach the CTFd through a tunnel
										</label>
										<p class="text-xs text-muted">
											For a CTFd that answers only inside a VPN, behind an SSH jump host or a proxy.
											Centrum connects through it to check the connection, then to sync.
										</p>
									</div>
									<Switch id="new-tunnel" bind:checked={tunnelOn} disabled={busy} />
								</div>
								{#if tunnelOn}
									<Field
										label="Tunnel name"
										for="new-tunnel-name"
										error={fieldMessage(tunnelErrors.name, 'Tunnel name')}
									>
										<Input
											id="new-tunnel-name"
											bind:value={tunnelName}
											placeholder="Organizer VPN"
											maxlength={100}
											autocomplete="off"
											invalid={!!tunnelErrors.name}
											disabled={busy}
										/>
									</Field>
									<TunnelFields
										bind:kind={tunnelKind}
										bind:form={tunnelForm}
										errors={tunnelErrors}
										disabled={busy}
										idPrefix="new-tunnel"
									/>
									<p class="text-xs text-muted">
										The server uses this config. One config works in one place at a time: give
										supervisors their own in Settings → Integrations.
									</p>
								{/if}
							{/snippet}
						</IntegrationFields>
					</section>

					<section class="flex flex-col gap-4">
						<h2 class="text-xs font-medium text-faint">Synchronisation</h2>
						<div class="flex flex-col rounded-lg border border-border">
							<div class="flex min-h-14 items-center gap-6 border-b border-border px-4 py-3">
								<div class="flex min-w-0 flex-1 flex-col gap-0.5">
									<label for="new-sync" class="text-sm font-medium text-fg">Automatic sync</label>
									<p class="text-xs text-muted">
										Discover new challenges, point changes and official solves.
									</p>
								</div>
								<Switch id="new-sync" bind:checked={syncEnabled} />
							</div>
							<div class="flex min-h-14 items-center gap-6 px-4 py-3">
								<div class="flex min-w-0 flex-1 flex-col gap-0.5">
									<label for="new-interval" class="text-sm font-medium text-fg">Interval</label>
									<p
										class="text-xs {errors['sync_interval_seconds'] ? 'text-danger' : 'text-muted'}"
									>
										{errors['sync_interval_seconds'] ??
											'Seconds between polls. Respect the CTF’s rate limits.'}
									</p>
								</div>
								<Input
									id="new-interval"
									type="number"
									min={15}
									step={5}
									bind:value={syncInterval}
									class="w-28"
									inputClass="text-right tabular"
									disabled={!syncEnabled}
									invalid={!!errors['sync_interval_seconds']}
								>
									{#snippet trailing()}<span class="text-xs text-faint">s</span>{/snippet}
								</Input>
							</div>
						</div>
					</section>
				{/if}

				{#if formError}
					<p role="alert" class="text-sm text-danger">{formError}</p>
				{/if}

				<div class="flex items-center gap-3 border-t border-border pt-5">
					<p class="flex-1 text-xs text-muted">
						{#if provider === 'ctfd'}
							{busy
								? `Connecting to ${hostOf(integration.base_url) || 'CTFd'}…`
								: 'Centrum checks the connection before creating anything.'}
						{:else}
							You can add challenges right after creating it.
						{/if}
					</p>
					<Button variant="ghost" href="/competitions">Cancel</Button>
					<Button
						type="submit"
						variant="primary"
						loading={busy}
						disabled={!canSubmit}
						shortcut="mod+enter"
					>
						{provider === 'ctfd' ? 'Connect and import' : 'Create competition'}
					</Button>
				</div>
			</form>
		{/if}
	</div>
</Page>
