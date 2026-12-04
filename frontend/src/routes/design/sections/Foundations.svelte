<script lang="ts">
	import {
		Bot,
		Flag,
		Inbox,
		LayoutDashboard,
		Lightbulb,
		ListFilter,
		ListTodo,
		OctagonAlert,
		Paperclip,
		Plus,
		RefreshCw,
		Search,
		Settings,
		SlidersHorizontal,
		Trophy,
		Users
	} from '@lucide/svelte';
	import Logo from '$lib/components/shell/Logo.svelte';
	import Section from '../Section.svelte';
	import Specimen from '../Specimen.svelte';

	const palettes: { title: string; tokens: [string, string][] }[] = [
		{
			title: 'Surfaces',
			tokens: [
				['--bg', 'bg-bg'],
				['--bg-subtle', 'bg-bg-subtle'],
				['--bg-muted', 'bg-bg-muted'],
				['--surface', 'bg-surface'],
				['--surface-hover', 'bg-surface-hover'],
				['--surface-active', 'bg-surface-active'],
				['--input-bg', 'bg-input'],
				['--control', 'bg-control']
			]
		},
		{
			title: 'Text & borders',
			tokens: [
				['--text', 'text-fg'],
				['--text-muted', 'text-muted'],
				['--text-faint', 'text-faint'],
				['--border', 'border-border'],
				['--border-strong', 'border-border-strong'],
				['--control-border', 'border-control-border']
			]
		},
		{
			title: 'Accent & feedback',
			tokens: [
				['--accent', 'bg-accent'],
				['--accent-hover', 'bg-accent-hover'],
				['--accent-subtle', 'bg-accent-subtle'],
				['--accent-text', 'text-accent-text'],
				['--focus-ring', 'outline-focus'],
				['--selection-bg', '::selection'],
				['--danger', 'text-danger'],
				['--success', 'text-success'],
				['--warning', 'text-warning'],
				['--info', 'text-info']
			]
		},
		{
			title: 'Challenge status',
			tokens: [
				['--status-unsolved', 'text-status-unsolved'],
				['--status-in-progress', 'text-status-in-progress'],
				['--status-solved', 'text-status-solved'],
				['--status-solved-pending', 'text-status-solved-pending'],
				['--status-official', 'text-status-official']
			]
		},
		{
			title: 'Reported status · freshness',
			tokens: [
				['--reported-working', 'bg-reported-working'],
				['--reported-idle', 'bg-reported-idle'],
				['--reported-blocked', 'bg-reported-blocked'],
				['--reported-finished', 'bg-reported-finished'],
				['--freshness-recent', 'bg-freshness-recent'],
				['--freshness-stale', 'bg-freshness-stale'],
				['--freshness-unknown', 'bg-freshness-unknown']
			]
		},
		{
			title: 'Message kinds',
			tokens: [
				['--kind-discussion', 'text-kind-discussion'],
				['--kind-finding', 'text-kind-finding'],
				['--kind-progress', 'text-kind-progress'],
				['--kind-blocker', 'text-kind-blocker'],
				['--kind-request', 'text-kind-request']
			]
		}
	];

	const type = [
		{
			cls: 'text-2xl font-semibold tracking-[-0.018em]',
			label: 'text-2xl · 24/32 · page title (large)',
			sample: 'DEF CON CTF Quals 2026'
		},
		{
			cls: 'text-xl font-semibold tracking-[-0.012em]',
			label: 'text-xl · 20/28 · page title',
			sample: 'quantum-notes'
		},
		{
			cls: 'text-lg font-medium',
			label: 'text-lg · 16/24 · section title',
			sample: 'Shared artifacts'
		},
		{
			cls: 'text-base font-medium',
			label: 'text-base · 14/20 · emphasis, dialog titles',
			sample: 'Create competition'
		},
		{
			cls: 'text-sm',
			label: 'text-sm · 13/20 · body (default)',
			sample: 'The export endpoint renders the title through a template.'
		},
		{
			cls: 'text-xs text-muted',
			label: 'text-xs · 12/16 · secondary',
			sample: 'Last human update 4m ago'
		},
		{
			cls: 'text-2xs font-medium text-faint',
			label: 'text-2xs · 11/16 · labels, kbd, badges',
			sample: 'In progress · 3'
		},
		{
			cls: 'font-mono text-xs',
			label: 'font-mono · JetBrains Mono',
			sample: "curl -H 'Authorization: Bearer ctm_…'"
		}
	];

	const icons = [
		Inbox,
		Search,
		Trophy,
		Flag,
		LayoutDashboard,
		ListTodo,
		Bot,
		Users,
		Settings,
		ListFilter,
		SlidersHorizontal,
		Plus,
		RefreshCw,
		Lightbulb,
		OctagonAlert,
		Paperclip
	];
</script>

<Section
	id="foundations"
	title="Foundations"
	description="Semantic tokens from src/lib/styles/tokens.css, mapped to Tailwind utilities in src/app.css. Never use raw colours."
>
	<div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
		{#each palettes as palette (palette.title)}
			<Specimen label={palette.title} flush>
				<div class="grid grid-cols-1 divide-y divide-border">
					{#each palette.tokens as [token, utility] (token)}
						<div class="flex h-9 items-center gap-3 px-3">
							<span
								class="size-5 shrink-0 rounded-sm"
								style:background={token.includes('border') ? 'var(--bg)' : `var(${token})`}
								style:border={token.includes('border')
									? `2px solid var(${token})`
									: '1px solid var(--border)'}
							></span>
							<code class="font-mono text-2xs text-fg">{token}</code>
							<span class="flex-1"></span>
							<code class="font-mono text-2xs text-faint">{utility}</code>
						</div>
					{/each}
				</div>
			</Specimen>
		{/each}
	</div>

	<Specimen label="Type scale" code="Inter Variable · 13 px body" flush>
		<div class="flex flex-col divide-y divide-border">
			{#each type as row (row.label)}
				<div class="flex items-baseline gap-6 px-4 py-2.5">
					<span class="w-72 shrink-0 font-mono text-2xs text-faint">{row.label}</span>
					<span class="min-w-0 truncate text-fg {row.cls}">{row.sample}</span>
				</div>
			{/each}
		</div>
	</Specimen>

	<div class="grid grid-cols-1 gap-4 lg:grid-cols-3">
		<Specimen label="Radius" code="rounded-sm/md/lg/xl">
			{#each [['rounded-sm', '4px'], ['rounded-md', '6px · default'], ['rounded-lg', '8px'], ['rounded-xl', '12px']] as [cls, px] (cls)}
				<div class="flex flex-col items-center gap-1.5">
					<div class="size-12 border border-border-strong bg-bg-subtle {cls}"></div>
					<span class="font-mono text-2xs text-faint">{px}</span>
				</div>
			{/each}
		</Specimen>
		<Specimen label="Spacing" code="4 px scale (p-1 = 4px)">
			<div class="flex items-end gap-2">
				{#each [1, 2, 3, 4, 6, 8] as n (n)}
					<div class="flex flex-col items-center gap-1.5">
						<div class="w-3 rounded-xs bg-accent/70" style:height="{n * 4}px"></div>
						<span class="font-mono text-2xs text-faint">{n * 4}</span>
					</div>
				{/each}
			</div>
		</Specimen>
		<Specimen label="Elevation" code="shadow-popover · shadow-dialog">
			<div
				class="grid size-16 place-items-center rounded-lg border border-border bg-surface text-2xs text-faint shadow-popover"
			>
				popover
			</div>
			<div
				class="grid size-16 place-items-center rounded-xl border border-border bg-surface text-2xs text-faint shadow-dialog"
			>
				dialog
			</div>
		</Specimen>
	</div>

	<div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
		<Specimen label="Icons" code="@lucide/svelte · 16 px · stroke 1.75">
			{#each icons as Icon, i (i)}
				<span
					class="grid size-8 place-items-center rounded-md text-muted hover:bg-surface-hover hover:text-fg"
				>
					<Icon />
				</span>
			{/each}
		</Specimen>
		<Specimen label="Logo" code="shell/Logo">
			<Logo size={32} />
			<Logo size={20} />
			<Logo size={24} wordmark />
		</Specimen>
	</div>
</Section>
