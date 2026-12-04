<script lang="ts">
	import { CircleDashed, CircleDot, LayoutGrid, List, Mail, Search, Users } from '@lucide/svelte';
	import ParticipantChip from '$lib/components/domain/ParticipantChip.svelte';
	import CategoryBadge from '$lib/components/domain/CategoryBadge.svelte';
	import MessageKindIcon from '$lib/components/domain/MessageKindIcon.svelte';
	import { Combobox, MultiSelect, type ComboboxOption } from '$lib/components/ui/combobox';
	import Avatar from '$lib/components/ui/Avatar.svelte';
	import Checkbox from '$lib/components/ui/Checkbox.svelte';
	import Field from '$lib/components/ui/Field.svelte';
	import Input from '$lib/components/ui/Input.svelte';
	import Kbd from '$lib/components/ui/Kbd.svelte';
	import SegmentedControl from '$lib/components/ui/SegmentedControl.svelte';
	import Select from '$lib/components/ui/Select.svelte';
	import Switch from '$lib/components/ui/Switch.svelte';
	import Textarea from '$lib/components/ui/Textarea.svelte';
	import { MESSAGE_KINDS, MESSAGE_KIND_LABEL, type MessageKind } from '$lib/types/domain';
	import { agents, challenges } from '../fixtures';
	import Section from '../Section.svelte';
	import Specimen from '../Specimen.svelte';

	let text = $state('');
	let note = $state('Textareas grow with their content.\nType a few lines to see it.');
	let kind = $state<MessageKind>('discussion');
	let status = $state('unsolved');
	let category = $state('');
	let recipients = $state<string[]>(['a-claude']);
	let view = $state('list');
	let checked = $state(true);
	let indeterminate = $state(true);
	let on = $state(true);

	const kindOptions = MESSAGE_KINDS.map((k) => ({ value: k, label: MESSAGE_KIND_LABEL[k] }));
	const statusOptions = [
		{ value: 'unsolved', label: 'Unsolved', icon: CircleDashed },
		{
			value: 'solved',
			label: 'Solved',
			icon: CircleDot,
			description: 'Marked solved by the team'
		},
		{ value: 'archived', label: 'Archived', disabled: true }
	];
	const categoryOptions: ComboboxOption[] = [...new Set(challenges.map((c) => c.category))].map(
		(c) => ({ value: c, label: c })
	);
	const selectedAgents = $derived(agents.filter((a) => recipients.includes(a.id)));
	const agentOptions: ComboboxOption[] = agents.map((a) => ({
		value: a.id,
		label: a.name,
		description: a.owner,
		keywords: [a.owner ?? ''],
		group: a.status === 'working' ? 'Working' : 'Other agents'
	}));
</script>

<Section
	id="forms"
	title="Inputs & selection"
	description="Fields are 32 px (sm 28 px) with a quiet border that turns accent on focus. Pickers are built on bits-ui and fully keyboard operable."
>
	<div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
		<Specimen
			label="Input"
			code={'<Input icon={Search} bind:value />'}
			class="flex-col items-stretch"
		>
			<Input placeholder="Challenge name" bind:value={text} />
			<Input icon={Search} placeholder="Filter challenges…" size="sm">
				{#snippet trailing()}<Kbd keys="/" variant="subtle" />{/snippet}
			</Input>
			<Input icon={Mail} value="not-an-email" invalid aria-label="Email" />
			<Input value="Disabled" disabled aria-label="Disabled" />
		</Specimen>
		<Specimen
			label="Field + Textarea (auto-grow)"
			code="<Field label hint error>"
			class="flex-col items-stretch"
		>
			<Field label="Objective" for="objective" hint="Shown to everyone on the challenge.">
				<Input id="objective" placeholder="Reviewing the updated attachment" />
			</Field>
			<Field label="Instance URL" for="url" error="Must be an http(s) URL.">
				<Input id="url" value="ctfd.example" invalid />
			</Field>
			<Field label="Note" for="note" optional>
				<Textarea id="note" bind:value={note} minRows={2} maxRows={6} />
			</Field>
		</Specimen>
	</div>

	<div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
		<Specimen label="Select" code="<Select options bind:value />">
			<Select options={kindOptions} bind:value={kind} class="w-44" aria-label="Message kind" />
			<Select
				options={statusOptions}
				bind:value={status}
				size="sm"
				class="w-40"
				aria-label="Status"
			/>
			<Select
				options={kindOptions}
				placeholder="Placeholder"
				class="w-36"
				aria-label="Empty select"
			/>
		</Specimen>
		<Specimen label="Combobox · MultiSelect" code={'<MultiSelect options bind:value item={…} />'}>
			<Combobox
				options={categoryOptions}
				bind:value={category}
				placeholder="Category"
				allowDeselect
				class="w-40"
				aria-label="Category"
			>
				{#snippet item({ option })}
					<CategoryBadge category={option.label} variant="dot" size="md" />
				{/snippet}
			</Combobox>
			<MultiSelect
				options={agentOptions}
				bind:value={recipients}
				placeholder="Everyone"
				searchPlaceholder="Send to agents…"
				class="w-52"
				aria-label="Recipients"
			>
				{#snippet item({ option })}
					<Avatar name={option.label} kind="agent" colorKey={option.value} size="xs" />
					<span class="min-w-0 flex-1 truncate">{option.label}</span>
					<span class="text-xs text-faint">{option.description}</span>
				{/snippet}
			</MultiSelect>
		</Specimen>
	</div>

	<div class="grid grid-cols-1 gap-4 lg:grid-cols-3">
		<Specimen label="Checkbox" code="<Checkbox bind:checked label />">
			<Checkbox bind:checked label="Only my challenges" />
			<Checkbox bind:indeterminate aria-label="Select all" />
			<Checkbox checked={false} aria-label="Unchecked" />
			<Checkbox disabled aria-label="Disabled" />
		</Specimen>
		<Specimen label="Switch" code="<Switch bind:checked label />">
			<Switch bind:checked={on} label="Sync enabled" />
			<Switch checked={false} aria-label="Off" />
			<Switch disabled aria-label="Disabled" />
		</Specimen>
		<Specimen label="SegmentedControl" code="<SegmentedControl options bind:value />">
			<SegmentedControl
				bind:value={view}
				aria-label="Layout"
				options={[
					{ value: 'list', label: 'List', icon: List },
					{ value: 'board', label: 'Board', icon: LayoutGrid }
				]}
			/>
			<SegmentedControl
				value="all"
				aria-label="Scope"
				size="md"
				options={[
					{ value: 'all', label: 'All' },
					{ value: 'mine', label: 'Mine', icon: Users },
					{ value: 'agents', label: 'Agents' }
				]}
			/>
		</Specimen>
	</div>

	<Specimen
		label="Recipient field (composition)"
		code="ParticipantChip variant=chip + MultiSelect custom trigger"
	>
		<div
			class="flex min-h-8 w-[28rem] flex-wrap items-center gap-1 rounded-md border border-control-border bg-input px-1.5 py-1 focus-within:border-accent"
		>
			<span class="px-1 text-xs text-muted">To</span>
			{#each selectedAgents as agent (agent.id)}
				<ParticipantChip
					kind="agent"
					name={agent.name}
					id={agent.id}
					freshness={agent.freshness}
					variant="chip"
					size="sm"
					onRemove={() => (recipients = recipients.filter((r) => r !== agent.id))}
				/>
			{/each}
			<MultiSelect
				options={agentOptions}
				bind:value={recipients}
				searchPlaceholder="Send to agents…"
			>
				{#snippet trigger({ props })}
					<button
						{...props}
						type="button"
						class="h-6 min-w-24 flex-1 rounded-sm px-1 text-left text-sm text-faint outline-none hover:text-muted"
					>
						{recipients.length ? 'Add agent…' : 'Everyone on the challenge'}
					</button>
				{/snippet}
			</MultiSelect>
		</div>
		<span class="flex items-center gap-1.5 text-xs text-muted">
			<MessageKindIcon {kind} size={14} />
			{MESSAGE_KIND_LABEL[kind]}
		</span>
	</Specimen>
</Section>
