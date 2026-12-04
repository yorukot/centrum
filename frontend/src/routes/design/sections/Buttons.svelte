<script lang="ts">
	import { ChevronDown, Ellipsis, Plus, RefreshCw, Trash2, UserPlus } from '@lucide/svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import Section from '../Section.svelte';
	import Specimen from '../Specimen.svelte';

	const variants = ['primary', 'secondary', 'ghost', 'danger'] as const;
</script>

<Section
	id="buttons"
	title="Buttons"
	description="Four variants, three sizes (xs 24 · sm 28 · md 32). Icon-only buttons get a tooltip that doubles as the accessible name."
>
	<Specimen
		label="Variants × sizes"
		code="<Button variant=&quot;primary&quot; size=&quot;sm&quot;>"
		flush
	>
		<div class="flex flex-col divide-y divide-border">
			{#each variants as variant (variant)}
				<div class="flex items-center gap-3 px-4 py-3">
					<span class="w-20 font-mono text-2xs text-faint">{variant}</span>
					<Button {variant} size="md">Create</Button>
					<Button {variant} size="sm">Create</Button>
					<Button {variant} size="xs">Create</Button>
					<Button {variant} icon={variant === 'danger' ? Trash2 : Plus}>
						{variant === 'danger' ? 'Revoke token' : 'New challenge'}
					</Button>
					<Button {variant} size="sm" icon={variant === 'danger' ? Trash2 : Plus} tooltip="Add" />
					<Button {variant} size="sm" disabled>Disabled</Button>
					<Button {variant} size="sm" loading>Saving</Button>
				</div>
			{/each}
		</div>
	</Specimen>

	<div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
		<Specimen label="Icon buttons" code={'<Button icon={X} tooltip="Close" shortcut="esc" />'}>
			<Button variant="ghost" size="xs" icon={Ellipsis} tooltip="More actions" />
			<Button variant="ghost" size="sm" icon={RefreshCw} tooltip="Sync now" />
			<Button variant="ghost" icon={UserPlus} tooltip="Invite" shortcut="i" />
			<Button variant="secondary" size="sm" icon={Ellipsis} tooltip="More" />
			<Button variant="primary" size="sm" icon={Plus} tooltip="New" shortcut="c" />
		</Specimen>
		<Specimen
			label="Shortcut hints, trailing icons, links"
			code="shortcut=&quot;c&quot; · iconRight · href"
		>
			<Button variant="primary" size="sm" icon={Plus} shortcut="c">New message</Button>
			<Button size="sm" iconRight={ChevronDown}>Display</Button>
			<Button variant="ghost" size="sm" href="/competitions">Competitions</Button>
		</Specimen>
	</div>
</Section>
