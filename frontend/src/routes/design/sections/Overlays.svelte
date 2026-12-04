<script lang="ts">
	import {
		Archive,
		ChevronDown,
		CircleDashed,
		CircleDot,
		Copy,
		Ellipsis,
		Link,
		LogIn,
		PanelRight,
		Pencil,
		Trash2
	} from '@lucide/svelte';
	import ChallengeStatusIcon from '$lib/components/domain/ChallengeStatusIcon.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import ConfirmDialog from '$lib/components/ui/ConfirmDialog.svelte';
	import * as ContextMenu from '$lib/components/ui/context-menu';
	import Dialog from '$lib/components/ui/Dialog.svelte';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu';
	import Field from '$lib/components/ui/Field.svelte';
	import Input from '$lib/components/ui/Input.svelte';
	import * as Popover from '$lib/components/ui/popover';
	import PropertyRow from '$lib/components/ui/PropertyRow.svelte';
	import Sheet from '$lib/components/ui/Sheet.svelte';
	import { toast } from '$lib/components/ui/toast';
	import Tooltip from '$lib/components/ui/Tooltip.svelte';
	import Section from '../Section.svelte';
	import Specimen from '../Specimen.svelte';

	let dialogOpen = $state(false);
	let confirmOpen = $state(false);
	let sheetOpen = $state(false);
	let showArchived = $state(false);
	let showAgents = $state(true);
	let grouping = $state('status');

	const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));
</script>

<Section
	id="overlays"
	title="Menus & overlays"
	description="Popovers and dialogs are the only surfaces with shadows. Dialogs push a keyboard scope so list shortcuts pause while they are open."
>
	<div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
		<Specimen
			label="DropdownMenu"
			code="import * as DropdownMenu from '$lib/components/ui/dropdown-menu'"
		>
			<DropdownMenu.Root>
				<DropdownMenu.Trigger>
					{#snippet child({ props })}
						<Button {...props} size="sm" iconRight={ChevronDown} data-testid="dropdown-trigger">
							Actions
						</Button>
					{/snippet}
				</DropdownMenu.Trigger>
				<DropdownMenu.Content class="w-60">
					<DropdownMenu.Item icon={LogIn} shortcut="j">Assign agent…</DropdownMenu.Item>
					<DropdownMenu.Item icon={Pencil} shortcut="o">Update objective…</DropdownMenu.Item>
					<DropdownMenu.Sub>
						<DropdownMenu.SubTrigger icon={CircleDot} hint="Unsolved">
							Status
						</DropdownMenu.SubTrigger>
						<DropdownMenu.SubContent>
							<DropdownMenu.RadioGroup value="unsolved">
								<DropdownMenu.RadioItem value="unsolved" icon={CircleDashed}>
									Unsolved
								</DropdownMenu.RadioItem>
								<DropdownMenu.RadioItem value="solved" icon={CircleDot}>
									Solved
								</DropdownMenu.RadioItem>
							</DropdownMenu.RadioGroup>
						</DropdownMenu.SubContent>
					</DropdownMenu.Sub>
					<DropdownMenu.Separator />
					<DropdownMenu.Group>
						<DropdownMenu.GroupHeading>View</DropdownMenu.GroupHeading>
						<DropdownMenu.CheckboxItem bind:checked={showAgents}>
							Show agents
						</DropdownMenu.CheckboxItem>
						<DropdownMenu.CheckboxItem bind:checked={showArchived}>
							Show missing challenges
						</DropdownMenu.CheckboxItem>
					</DropdownMenu.Group>
					<DropdownMenu.Separator />
					<DropdownMenu.Item icon={Link} shortcut="mod+shift+c">Copy link</DropdownMenu.Item>
					<DropdownMenu.Item icon={Trash2} variant="danger">Leave challenge</DropdownMenu.Item>
				</DropdownMenu.Content>
			</DropdownMenu.Root>

			<DropdownMenu.Root>
				<DropdownMenu.Trigger>
					{#snippet child({ props })}
						<Button {...props} variant="ghost" size="sm" icon={Ellipsis} aria-label="More" />
					{/snippet}
				</DropdownMenu.Trigger>
				<DropdownMenu.Content>
					<DropdownMenu.RadioGroup bind:value={grouping}>
						<DropdownMenu.GroupHeading>Group by</DropdownMenu.GroupHeading>
						<DropdownMenu.RadioItem value="status">Status</DropdownMenu.RadioItem>
						<DropdownMenu.RadioItem value="category">Category</DropdownMenu.RadioItem>
						<DropdownMenu.RadioItem value="none">No grouping</DropdownMenu.RadioItem>
					</DropdownMenu.RadioGroup>
				</DropdownMenu.Content>
			</DropdownMenu.Root>
		</Specimen>

		<Specimen label="ContextMenu" code="right-click the row">
			<ContextMenu.Root>
				<ContextMenu.Trigger
					class="flex h-9 w-full items-center gap-3 rounded-md border border-dashed border-border-strong px-3 text-sm text-muted"
				>
					<ChallengeStatusIcon status="unsolved" />
					<span class="text-fg">quantum-notes</span>
					<span class="flex-1"></span>
					<span class="text-xs">Right-click me</span>
				</ContextMenu.Trigger>
				<ContextMenu.Content class="w-56">
					<ContextMenu.Item icon={LogIn}>Assign agent…</ContextMenu.Item>
					<ContextMenu.Item icon={Copy} shortcut="mod+c">Copy name</ContextMenu.Item>
					<ContextMenu.Item icon={Link}>Copy link</ContextMenu.Item>
					<ContextMenu.Separator />
					<ContextMenu.Item icon={Archive} variant="danger">Mark as missing</ContextMenu.Item>
				</ContextMenu.Content>
			</ContextMenu.Root>
		</Specimen>
	</div>

	<div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
		<Specimen
			label="Popover · Tooltip"
			code={'<Tooltip content shortcut>{#snippet trigger({ props })}…'}
		>
			<Popover.Root>
				<Popover.Trigger>
					{#snippet child({ props })}
						<Button {...props} size="sm">Edit objective</Button>
					{/snippet}
				</Popover.Trigger>
				<Popover.Content class="flex w-80 flex-col gap-3">
					<Field label="Current objective" for="popover-objective">
						<Input id="popover-objective" value="Escaping the Jinja2 sandbox" />
					</Field>
					<div class="flex justify-end gap-2">
						<Popover.Close>
							{#snippet child({ props })}
								<Button {...props} data-state={undefined} variant="ghost" size="sm">Cancel</Button>
							{/snippet}
						</Popover.Close>
						<Button variant="primary" size="sm">Save</Button>
					</div>
				</Popover.Content>
			</Popover.Root>

			<Tooltip content="Open command menu" shortcut="mod+k">
				{#snippet trigger({ props })}
					<Button {...props} size="sm" variant="ghost">Hover me</Button>
				{/snippet}
			</Tooltip>
			<Tooltip content="Last API request 14:03:12. Centrum only sees requests." side="bottom">
				{#snippet trigger({ props })}
					<span
						{...props}
						class="text-xs text-muted underline decoration-dotted underline-offset-2"
					>
						last seen 4m ago
					</span>
				{/snippet}
			</Tooltip>
		</Specimen>

		<Specimen label="Dialog · ConfirmDialog · Sheet · Toast" code="<Dialog bind:open title footer>">
			<Button size="sm" onclick={() => (dialogOpen = true)} data-testid="open-dialog">
				Dialog
			</Button>
			<Button size="sm" variant="danger" onclick={() => (confirmOpen = true)}>Revoke…</Button>
			<Button
				size="sm"
				icon={PanelRight}
				onclick={() => (sheetOpen = true)}
				data-testid="open-sheet"
			>
				Sheet
			</Button>
			<Button
				size="sm"
				variant="ghost"
				onclick={() =>
					toast.success('Competition synced', { description: '42 challenges · 3 new' })}
			>
				Success
			</Button>
			<Button
				size="sm"
				variant="ghost"
				data-testid="toast-error"
				onclick={() =>
					toast.error('Sync failed', {
						description: 'CTFd answered 429 Too Many Requests. Showing data from 14:02.',
						action: { label: 'Retry', onClick: () => toast('Retrying…') }
					})}
			>
				Error
			</Button>
			<Button
				size="sm"
				variant="ghost"
				onclick={() =>
					toast.promise(wait(1500), { loading: 'Syncing…', success: 'Synced', error: 'Failed' })}
			>
				Promise
			</Button>
		</Specimen>
	</div>
</Section>

<Dialog
	bind:open={dialogOpen}
	title="New competition"
	description="Import challenges from CTFd, or manage them manually."
>
	<div class="flex flex-col gap-4">
		<Field label="Name" for="dialog-name">
			<Input id="dialog-name" placeholder="DEF CON CTF Quals 2026" />
		</Field>
		<Field label="CTFd URL" for="dialog-url" hint="The instance's base URL, without /api.">
			<Input id="dialog-url" placeholder="https://ctf.example.com" />
		</Field>
	</div>
	{#snippet footer()}
		<Button variant="ghost" onclick={() => (dialogOpen = false)}>Cancel</Button>
		<Button variant="primary" shortcut="mod+enter">Create competition</Button>
	{/snippet}
</Dialog>

<ConfirmDialog
	bind:open={confirmOpen}
	title="Revoke token?"
	description="Agents using ctm_4f2a… stop working immediately. This can't be undone."
	confirmLabel="Revoke token"
	variant="danger"
	onConfirm={() => wait(800).then(() => void toast('Token revoked'))}
/>

<Sheet bind:open={sheetOpen} title="ada-claude-1 · quantum-notes">
	{#snippet actions()}
		<Button variant="ghost" size="sm" icon={Link} tooltip="Copy link" />
	{/snippet}
	<div class="flex flex-col">
		<PropertyRow label="Owner">Ada Park</PropertyRow>
		<PropertyRow label="Objective">Escaping the Jinja2 sandbox</PropertyRow>
		<PropertyRow label="Joined">42 minutes ago</PropertyRow>
	</div>
</Sheet>
