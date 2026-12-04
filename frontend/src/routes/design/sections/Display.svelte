<script lang="ts">
	import { Activity, Flag, MessageSquare, Paperclip, Tag } from '@lucide/svelte';
	import Avatar from '$lib/components/ui/Avatar.svelte';
	import AvatarStack from '$lib/components/ui/AvatarStack.svelte';
	import Badge from '$lib/components/ui/Badge.svelte';
	import Chip from '$lib/components/ui/Chip.svelte';
	import EmptyState from '$lib/components/ui/EmptyState.svelte';
	import Kbd from '$lib/components/ui/Kbd.svelte';
	import Separator from '$lib/components/ui/Separator.svelte';
	import Skeleton from '$lib/components/ui/Skeleton.svelte';
	import SkeletonList from '$lib/components/ui/SkeletonList.svelte';
	import Spinner from '$lib/components/ui/Spinner.svelte';
	import * as Tabs from '$lib/components/ui/tabs';
	import Button from '$lib/components/ui/Button.svelte';
	import { agents, humans, people } from '../fixtures';
	import Section from '../Section.svelte';
	import Specimen from '../Specimen.svelte';

	const tones = ['neutral', 'accent', 'success', 'warning', 'danger', 'info'] as const;
	let tab = $state('messages');
	let view = $state('all');
	let tags = $state(['jinja2', 'ssti', 'sandbox-escape']);
</script>

<Section
	id="display"
	title="Display"
	description="Badges, chips, avatars and tabs. Humans are circles with initials; agents are rounded squares with a bot glyph."
>
	<div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
		<Specimen label="Badge" code="<Badge tone variant dot icon>" class="flex-col items-start">
			<div class="flex flex-wrap gap-2">
				{#each tones as tone (tone)}<Badge {tone}>{tone}</Badge>{/each}
			</div>
			<div class="flex flex-wrap gap-2">
				{#each tones as tone (tone)}<Badge {tone} variant="outline" dot>{tone}</Badge>{/each}
			</div>
			<div class="flex flex-wrap gap-2">
				<Badge size="md" icon={Paperclip}>3 files</Badge>
				<Badge size="md" tone="accent" icon={Activity}>2 active agents</Badge>
				<Badge size="md" tone="danger" dot>1 blocker</Badge>
			</div>
		</Specimen>
		<Specimen
			label="Chip · Kbd"
			code="<Chip label onRemove> · <Kbd keys=&quot;mod+k&quot; />"
			class="flex-col items-start"
		>
			<div class="flex flex-wrap gap-1.5">
				{#each tags as t (t)}
					<Chip label={t} icon={Tag} onRemove={() => (tags = tags.filter((x) => x !== t))} />
				{/each}
				<Chip label="Ada Park" onclick={() => {}}>
					{#snippet leading()}<Avatar name="Ada Park" size="xs" />{/snippet}
				</Chip>
				<Chip label="small" size="sm" />
			</div>
			<div class="flex flex-wrap items-center gap-3 text-xs text-muted">
				<Kbd keys="mod+k" />
				<Kbd keys="g i" />
				<Kbd keys="shift+enter" />
				<Kbd keys="?" />
				<Kbd keys="esc" />
				<Kbd keys="j" variant="subtle" />
				<Kbd>Space</Kbd>
			</div>
		</Specimen>
	</div>

	<div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
		<Specimen
			label="Avatar"
			code="<Avatar name kind size=&quot;xs|sm|md|lg|xl&quot; />"
			class="flex-col items-start"
		>
			<div class="flex items-end gap-3">
				{#each ['xs', 'sm', 'md', 'lg', 'xl'] as const as size (size)}
					<Avatar name="Ada Park" {size} />
				{/each}
				<span class="mx-1 h-8 w-px bg-border"></span>
				{#each ['xs', 'sm', 'md', 'lg', 'xl'] as const as size (size)}
					<Avatar name="ada-claude-1" kind="agent" {size} />
				{/each}
			</div>
			<div class="flex items-center gap-2">
				{#each people as person (person.id)}
					<Avatar name={person.name} kind={person.kind} colorKey={person.id} size="md" />
				{/each}
			</div>
		</Specimen>
		<Specimen label="AvatarStack" code={'<AvatarStack people max={3} />'}>
			<AvatarStack people={humans} />
			<AvatarStack people={[...humans, ...agents]} max={4} size="md" />
			<AvatarStack people={agents.slice(0, 2)} size="xs" />
			<AvatarStack people={[humans[0]!]} />
		</Specimen>
	</div>

	<div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
		<Specimen
			label="Tabs"
			code="Tabs.List variant=&quot;underline&quot; | &quot;pill&quot;"
			class="flex-col items-stretch gap-5"
		>
			<Tabs.Root bind:value={tab}>
				<Tabs.List>
					<Tabs.Trigger value="messages" icon={MessageSquare} count={42}>Messages</Tabs.Trigger>
					<Tabs.Trigger value="activity" icon={Activity}>Activity</Tabs.Trigger>
					<Tabs.Trigger value="files" icon={Paperclip} count={3}>Files</Tabs.Trigger>
				</Tabs.List>
				<Tabs.Content value="messages" class="pt-3 text-sm text-muted">
					Message timeline
				</Tabs.Content>
				<Tabs.Content value="activity" class="pt-3 text-sm text-muted">Activity feed</Tabs.Content>
				<Tabs.Content value="files" class="pt-3 text-sm text-muted">
					Attachments and artifacts
				</Tabs.Content>
			</Tabs.Root>
			<Tabs.Root bind:value={view}>
				<Tabs.List variant="pill">
					<Tabs.Trigger value="all">All challenges</Tabs.Trigger>
					<Tabs.Trigger value="active" count={6}>Active</Tabs.Trigger>
					<Tabs.Trigger value="blocked" count={1}>Blocked</Tabs.Trigger>
				</Tabs.List>
			</Tabs.Root>
		</Specimen>
		<Specimen label="Spinner · Skeleton · Separator" class="flex-col items-stretch">
			<div class="flex items-center gap-4">
				<Spinner size={14} />
				<Spinner />
				<Spinner size={20} class="text-accent" />
				<Separator orientation="vertical" class="h-5" />
				<Skeleton class="h-3 w-32" />
				<Skeleton class="size-5 rounded-full" />
			</div>
			<Separator />
			<div class="-mx-4 -mb-4"><SkeletonList rows={3} /></div>
		</Specimen>
	</div>

	<div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
		<Specimen label="EmptyState (md)" code="<EmptyState icon title description>" flush>
			<EmptyState
				icon={Flag}
				title="No challenges yet"
				description="Connect a CTFd instance to import challenges, or add them manually."
			>
				<Button variant="primary" size="sm">Connect CTFd</Button>
				<Button size="sm">Add manually</Button>
			</EmptyState>
		</Specimen>
		<Specimen label="EmptyState (sm)" flush>
			<EmptyState
				size="sm"
				icon={MessageSquare}
				title="No messages"
				description="Findings, blockers and requests from humans and agents appear here."
			/>
		</Specimen>
	</div>
</Section>
