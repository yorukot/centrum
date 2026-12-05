<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { untrack } from 'svelte';
	import { Archive, ArchiveRestore, Hand, ListTodo, Plus, RefreshCw, Trophy } from '@lucide/svelte';
	import { ApiError, api, notifyError, unwrap, type Schema } from '$lib/api';
	import { realtime } from '$lib/api/events';
	import SyncStatusIndicator, {
		syncIndicatorStatus
	} from '$lib/components/domain/SyncStatusIndicator.svelte';
	import SettingsPage from '$lib/components/shell/SettingsPage.svelte';
	import SettingsRow from '$lib/components/shell/SettingsRow.svelte';
	import SettingsSection from '$lib/components/shell/SettingsSection.svelte';
	import Badge from '$lib/components/ui/Badge.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import ConfirmDialog from '$lib/components/ui/ConfirmDialog.svelte';
	import EmptyState from '$lib/components/ui/EmptyState.svelte';
	import Input from '$lib/components/ui/Input.svelte';
	import RelativeTime from '$lib/components/ui/RelativeTime.svelte';
	import Select from '$lib/components/ui/Select.svelte';
	import Skeleton from '$lib/components/ui/Skeleton.svelte';
	import Switch from '$lib/components/ui/Switch.svelte';
	import { toast } from '$lib/components/ui/toast';
	import LoadError from '$lib/features/common/LoadError.svelte';
	import IntegrationFields from '$lib/features/competitions/IntegrationFields.svelte';
	import {
		hasNewCredentials,
		hostOf,
		integrationFormFrom,
		toIntegrationInput
	} from '$lib/features/competitions/integration';
	import SyncHistory from '$lib/features/competitions/SyncHistory.svelte';
	import TunnelsSection from '$lib/features/competitions/TunnelsSection.svelte';
	import { triggerSync } from '$lib/features/competitions/sync';
	import { useCommands } from '$lib/keyboard';
	import { app } from '$lib/stores/app.svelte';
	import { Resource } from '$lib/utils/resource.svelte';

	type Competition = Schema<'Competition'>;

	const competitionId = $derived(
		page.url.searchParams.get('competition') ?? app.competition?.id ?? ''
	);

	const competition = new Resource(() =>
		unwrap(api.GET('/competitions/{competitionId}', { params: { path: { competitionId } } }))
	);
	const sync = new Resource(() =>
		unwrap(
			api.GET('/competitions/{competitionId}/sync', {
				params: { path: { competitionId }, query: { limit: 20 } }
			})
		)
	);

	const c = $derived(competition.data?.id === competitionId ? competition.data : null);
	const isProvider = $derived(c?.provider_kind === 'ctfd');
	const archived = $derived(!!c?.archived_at);

	$effect(() => {
		if (!competitionId) return;
		competition.clear();
		sync.clear();
		void competition.reload();
		void sync.reload();
	});

	function refresh() {
		void competition.reload({ silent: true });
		void sync.reload({ silent: true });
	}

	// Live sync status: completion events, plus a slow poll while a run is in flight.
	$effect(() => {
		const id = competitionId;
		const offs = [
			realtime.on('sync.completed', (event) => {
				if (event.data.run.competition_id === id) refresh();
			}),
			realtime.onReconnect(refresh)
		];
		return () => offs.forEach((off) => off());
	});
	$effect(() => {
		if (sync.data?.current_run?.status !== 'running') return;
		const timer = setInterval(refresh, 3000);
		return () => clearInterval(timer);
	});

	function selectCompetition(id: string) {
		void goto(`/settings/integrations?competition=${id}`, { replaceState: true, noScroll: true });
	}

	function applyCompetition(next: Competition) {
		competition.set(next);
		app.patchCompetition(next);
	}

	// --- connection -------------------------------------------------------------
	let form = $state(integrationFormFrom(null));
	let clearCredentials = $state(false);
	let errors = $state<Record<string, string>>({});
	let providerError = $state<string | null>(null);
	let saving = $state(false);

	const stored = $derived(c?.integration ?? null);
	const storedAuthMode = $derived(stored?.has_credentials ? stored.auth_mode : null);

	function resetForm() {
		form = integrationFormFrom(stored);
		clearCredentials = false;
		errors = {};
		providerError = null;
	}

	// Re-seed only when another competition loads or its integration really changed
	// (not on every background refresh, which would wipe what the user is typing).
	const storedKey = $derived(`${c?.id ?? ''}:${stored?.updated_at ?? ''}`);
	$effect(() => {
		void storedKey;
		untrack(resetForm);
	});

	const dirty = $derived.by(() => {
		if (!stored) return false;
		const base = integrationFormFrom(stored);
		return (
			clearCredentials ||
			hasNewCredentials(form) ||
			form.base_url.trim() !== base.base_url ||
			form.auth_mode !== base.auth_mode ||
			form.verify_tls !== base.verify_tls ||
			form.user_mode !== base.user_mode
		);
	});

	async function saveConnection() {
		if (!c || saving) return;
		saving = true;
		errors = {};
		providerError = null;
		try {
			const mode = clearCredentials ? 'clear' : hasNewCredentials(form) ? 'form' : 'keep';
			const integration = await unwrap(
				api.PUT('/competitions/{competitionId}/integration', {
					params: { path: { competitionId: c.id } },
					body: toIntegrationInput(form, mode)
				})
			);
			applyCompetition({ ...c, integration });
			toast.success('Connection saved', {
				description: `Verified with ${hostOf(integration.base_url)}.`
			});
		} catch (e) {
			if (!(e instanceof ApiError)) notifyError(e, 'Could not save the connection');
			else if (e.is('provider-error')) providerError = e.message;
			else if (e.is('validation')) errors = e.fieldErrors;
			else notifyError(e, 'Could not save the connection');
		} finally {
			saving = false;
		}
	}

	// --- synchronisation settings ---------------------------------------------
	let intervalError = $state<string | null>(null);
	const storedInterval = $derived(c?.sync_interval_seconds ?? null);
	/** Editable copy; re-seeded only when the stored value changes. */
	let interval = $derived<number | null>(storedInterval);

	async function patch(body: Schema<'UpdateCompetitionRequest'>, success?: string) {
		if (!c) return;
		try {
			const next = await unwrap(
				api.PATCH('/competitions/{competitionId}', {
					params: { path: { competitionId: c.id } },
					body
				})
			);
			applyCompetition(next);
			if (success) toast.success(success);
			void sync.reload({ silent: true });
			return next;
		} catch (e) {
			if (e instanceof ApiError && e.is('validation') && body.sync_interval_seconds !== undefined)
				intervalError = e.fieldErrors.sync_interval_seconds ?? e.message;
			else notifyError(e, 'Could not update the competition');
			throw e;
		}
	}

	async function toggleSync(enabled: boolean) {
		await patch(
			{ sync_enabled: enabled },
			enabled ? 'Automatic sync enabled' : 'Automatic sync paused'
		).catch(() => {});
	}

	async function saveInterval() {
		intervalError = null;
		if (!c || interval === null || interval === c.sync_interval_seconds) return;
		await patch({ sync_interval_seconds: interval }, 'Sync interval updated').catch(() => {});
	}

	let syncing = $state(false);
	async function syncNow() {
		if (!c) return;
		syncing = true;
		if (await triggerSync(c.id)) refresh();
		syncing = false;
	}

	// --- archive ------------------------------------------------------------------
	let archiveOpen = $state(false);

	async function archive() {
		if (!c) return;
		try {
			await unwrap(
				api.DELETE('/competitions/{competitionId}', { params: { path: { competitionId: c.id } } })
			);
		} catch (e) {
			notifyError(e, 'Could not archive the competition');
			throw e;
		}
		toast.success(`Archived ${c.name}`);
		await app.refreshCompetitions();
		void app.refreshCategories();
		await goto('/competitions');
	}

	async function restore() {
		await patch({ archived: false }, 'Competition restored').catch(() => {});
		void app.refreshCompetitions();
	}

	const options = $derived.by(() => {
		const list = app.competitions.map((x) => ({
			value: x.id,
			label: x.name,
			description: x.provider_kind === 'ctfd' ? 'CTFd' : 'Manual'
		}));
		if (c && !list.some((x) => x.value === c.id))
			list.push({ value: c.id, label: c.name, description: 'Archived' });
		return list;
	});

	useCommands(() => [
		{
			id: 'integrations.sync',
			label: `Sync ${c?.name ?? 'competition'} now`,
			group: 'Integrations',
			icon: RefreshCw,
			keywords: ['sync', 'refresh', 'import', 'ctfd'],
			priority: 5,
			when: () => isProvider && !archived,
			run: syncNow
		},
		{
			id: 'integrations.archive',
			label: `Archive ${c?.name ?? 'competition'}…`,
			group: 'Integrations',
			icon: Archive,
			when: () => !!c && app.isAdmin && !archived,
			run: () => (archiveOpen = true)
		}
	]);
</script>

<SettingsPage
	title="Integrations"
	description="Competition providers, tunnels and synchronisation. Credentials and tunnel configs are stored encrypted."
>
	{#if !competitionId && app.competitionsError}
		<div class="rounded-lg border border-border">
			<LoadError
				error={app.competitionsError}
				what="competitions"
				onRetry={() => void app.refreshCompetitions()}
			/>
		</div>
	{:else if !competitionId}
		<div class="rounded-lg border border-border">
			<EmptyState
				icon={Trophy}
				title="No competitions"
				description="Provider settings belong to a competition. Create one to connect a CTFd instance."
			>
				<Button variant="primary" size="sm" icon={Plus} href="/competitions/new">
					New competition
				</Button>
			</EmptyState>
		</div>
	{:else}
		<div class="flex items-center gap-3">
			<label for="integration-competition" class="text-sm font-medium text-fg">Competition</label>
			<Select
				id="integration-competition"
				{options}
				value={competitionId}
				onValueChange={selectCompetition}
				class="w-72"
				placeholder="Choose a competition"
			/>
			<span class="flex-1"></span>
			{#if c}
				<SyncStatusIndicator
					status={syncIndicatorStatus(c.last_sync_status, c.provider_kind)}
					lastSuccessAt={c.last_successful_sync_at}
					error={c.last_sync_error}
				/>
			{/if}
		</div>

		{#if competition.error && !c}
			<div class="rounded-lg border border-border">
				<LoadError
					error={competition.error}
					what="the competition"
					onRetry={() => void competition.reload()}
				/>
			</div>
		{:else if !c}
			<div class="flex flex-col gap-3 rounded-lg border border-border p-4">
				<Skeleton class="h-4 w-40" />
				<Skeleton class="h-8 w-full" />
				<Skeleton class="h-4 w-64" />
			</div>
		{:else}
			{#if archived}
				<div
					class="flex items-center gap-3 rounded-lg border border-border bg-bg-subtle px-4 py-3 text-sm"
				>
					<Archive class="size-4 shrink-0 text-muted" />
					<span class="flex-1 text-muted">
						Archived <RelativeTime date={c.archived_at} />. Synchronisation is stopped.
					</span>
					{#if app.isAdmin}
						<Button size="sm" icon={ArchiveRestore} onclick={restore}>Restore</Button>
					{/if}
				</div>
			{/if}

			<TunnelsSection competition={c} />

			{#if !isProvider}
				<SettingsSection title="Provider">
					<div class="flex items-start gap-3 px-4 py-4">
						<span
							class="grid size-8 shrink-0 place-items-center rounded-md border border-border bg-bg-subtle text-muted"
						>
							<Hand class="size-4" />
						</span>
						<div class="flex min-w-0 flex-1 flex-col gap-0.5">
							<span class="text-sm font-medium text-fg">Manual competition</span>
							<span class="text-xs text-muted">
								Challenges are created and edited in Centrum. There is no provider to connect, so
								nothing is synchronised and solves are tracked internally.
							</span>
						</div>
						<Button size="sm" icon={ListTodo} href="/competitions/{c.id}/challenges">
							Challenges
						</Button>
					</div>
				</SettingsSection>
			{:else}
				<SettingsSection
					title="Connection"
					description="Centrum verifies the connection before saving. Agents never receive these credentials."
				>
					<div class="px-4 pt-4 pb-4">
						<IntegrationFields
							bind:form
							bind:clearCredentials
							{errors}
							{providerError}
							{storedAuthMode}
							disabled={saving || archived || !app.isAdmin}
							idPrefix="settings"
						/>
					</div>
					<div class="flex items-center gap-2 border-t border-border px-4 py-3">
						<span class="flex-1 text-xs text-faint">
							{#if !app.isAdmin}
								Only owners and admins change the connection.
							{/if}
							{#if stored}Last changed <RelativeTime date={stored.updated_at} />{/if}
						</span>
						{#if app.isAdmin}
							<Button size="sm" variant="ghost" disabled={!dirty || saving} onclick={resetForm}>
								Reset
							</Button>
							<Button
								size="sm"
								variant="primary"
								loading={saving}
								disabled={!dirty || archived}
								onclick={saveConnection}
							>
								Save and verify
							</Button>
						{/if}
					</div>
				</SettingsSection>

				<SettingsSection title="Synchronisation">
					<SettingsRow
						label="Automatic sync"
						for="sync-enabled"
						description="Discover new challenges, point changes, files and official solves."
					>
						<Switch
							id="sync-enabled"
							checked={c.sync_enabled}
							onCheckedChange={toggleSync}
							disabled={archived}
						/>
					</SettingsRow>
					<SettingsRow
						label="Interval"
						for="sync-interval"
						description={intervalError ?? 'Seconds between polls. Respect the CTF’s rate limits.'}
					>
						<Input
							id="sync-interval"
							type="number"
							min={10}
							step={10}
							size="sm"
							bind:value={interval}
							class="w-24"
							inputClass="text-right tabular"
							invalid={!!intervalError}
							disabled={!c.sync_enabled || archived}
							onblur={saveInterval}
							onkeydown={(e: KeyboardEvent) => {
								if (e.key === 'Enter') void saveInterval();
							}}
						>
							{#snippet trailing()}<span class="text-xs text-faint">s</span>{/snippet}
						</Input>
					</SettingsRow>
					<SettingsRow
						label="Status"
						description={c.last_successful_sync_at
							? undefined
							: 'Challenges appear after the first successful sync.'}
					>
						<div class="flex items-center gap-3">
							<span class="flex flex-col items-end gap-0.5 text-xs">
								<SyncStatusIndicator
									status={syncIndicatorStatus(
										sync.data?.current_run ? 'running' : c.last_sync_status,
										c.provider_kind
									)}
									lastSuccessAt={c.last_successful_sync_at}
									error={c.last_sync_error}
								/>
								{#if c.sync_enabled && c.next_sync_at && !archived}
									<span class="text-faint">
										Next <RelativeTime date={c.next_sync_at} tooltip={false} />
									</span>
								{/if}
							</span>
							<Button
								size="sm"
								icon={RefreshCw}
								loading={syncing}
								disabled={archived || sync.data?.current_run?.status === 'running'}
								onclick={syncNow}
							>
								Sync now
							</Button>
						</div>
					</SettingsRow>
					{#if c.last_sync_status === 'failed' && c.last_sync_error}
						<div class="flex flex-col gap-1.5 border-b border-border px-4 py-3 last:border-0">
							<span class="flex items-center gap-2 text-sm font-medium text-fg">
								Last error
								<Badge tone="danger">Failed</Badge>
							</span>
							<p class="font-mono text-xs break-words text-muted">{c.last_sync_error}</p>
							{#if c.last_successful_sync_at}
								<p class="text-xs text-faint">
									Showing data from the last successful sync, <RelativeTime
										date={c.last_successful_sync_at}
									/>.
								</p>
							{/if}
						</div>
					{/if}
				</SettingsSection>

				<SettingsSection title="Sync history" description="The 20 most recent runs.">
					{#if sync.error && !sync.data}
						<LoadError
							error={sync.error}
							what="sync history"
							size="sm"
							onRetry={() => void sync.reload()}
						/>
					{:else if !sync.data}
						<div class="flex flex-col gap-2 p-4">
							<Skeleton class="h-4 w-full" />
							<Skeleton class="h-4 w-5/6" />
							<Skeleton class="h-4 w-4/6" />
						</div>
					{:else}
						<SyncHistory runs={sync.data.recent_runs} />
					{/if}
				</SettingsSection>
			{/if}

			{#if app.isAdmin && !archived}
				<SettingsSection title="Danger zone">
					<SettingsRow
						label="Archive competition"
						description="Stops synchronisation and removes it from the sidebar. Nothing is deleted; restore it from Competitions."
					>
						<Button size="sm" variant="danger" icon={Archive} onclick={() => (archiveOpen = true)}>
							Archive
						</Button>
					</SettingsRow>
				</SettingsSection>
			{/if}
		{/if}
	{/if}
</SettingsPage>

<ConfirmDialog
	bind:open={archiveOpen}
	title="Archive {c?.name ?? 'competition'}?"
	description="Synchronisation stops and it leaves the sidebar. Nothing is deleted: challenges, messages and activity are kept, and you can restore it from Competitions."
	confirmLabel="Archive"
	variant="danger"
	onConfirm={archive}
/>
