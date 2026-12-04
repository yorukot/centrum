<script lang="ts">
	import { Monitor, Moon, Sun } from '@lucide/svelte';
	import Logo from '$lib/components/shell/Logo.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import SegmentedControl from '$lib/components/ui/SegmentedControl.svelte';
	import { theme, type ThemePreference } from '$lib/stores/theme.svelte';
	import Buttons from './sections/Buttons.svelte';
	import Content from './sections/Content.svelte';
	import Display from './sections/Display.svelte';
	import Domain from './sections/Domain.svelte';
	import Forms from './sections/Forms.svelte';
	import Foundations from './sections/Foundations.svelte';
	import Keyboard from './sections/Keyboard.svelte';
	import Lists from './sections/Lists.svelte';
	import Overlays from './sections/Overlays.svelte';

	const sections = [
		{ id: 'foundations', label: 'Foundations' },
		{ id: 'buttons', label: 'Buttons' },
		{ id: 'forms', label: 'Inputs & selection' },
		{ id: 'overlays', label: 'Menus & overlays' },
		{ id: 'display', label: 'Display' },
		{ id: 'lists', label: 'Lists' },
		{ id: 'domain', label: 'Domain' },
		{ id: 'content', label: 'Content' },
		{ id: 'keyboard', label: 'Keyboard' }
	];

	let active = $state('foundations');

	// Highlight the section nearest the top of the viewport.
	function trackSections(node: HTMLElement) {
		const observer = new IntersectionObserver(
			(entries) => {
				for (const entry of entries) {
					if (entry.isIntersecting) active = entry.target.id;
				}
			},
			{ rootMargin: '-56px 0px -70% 0px' }
		);
		for (const s of node.querySelectorAll('section[id]')) observer.observe(s);
		return () => observer.disconnect();
	}
</script>

<svelte:head><title>Design system · Centrum</title></svelte:head>

<div class="min-h-dvh bg-bg">
	<header
		class="sticky top-0 z-30 flex h-header items-center gap-3 border-b border-border bg-bg/85 px-5 backdrop-blur-md"
	>
		<a
			href="/"
			class="flex items-center gap-2 rounded-md outline-none focus-visible:outline-2 focus-visible:outline-focus"
		>
			<Logo size={22} wordmark />
		</a>
		<span class="h-4 w-px bg-border"></span>
		<span class="text-sm text-muted">Design system</span>
		<span class="flex-1"></span>
		<Button variant="ghost" size="sm" href="/">Open app</Button>
		<SegmentedControl
			bind:value={() => theme.preference, (v) => (theme.preference = v as ThemePreference)}
			aria-label="Theme"
			options={[
				{ value: 'light', label: 'Light', icon: Sun },
				{ value: 'dark', label: 'Dark', icon: Moon },
				{ value: 'system', label: 'System', icon: Monitor }
			]}
		/>
	</header>

	<div class="mx-auto flex max-w-[1280px] gap-10 px-6">
		<nav
			aria-label="Sections"
			class="sticky top-header hidden h-[calc(100dvh-var(--header-height))] w-44 shrink-0 flex-col gap-px pt-8 lg:flex"
		>
			<span class="mb-2 px-2 text-2xs font-medium text-faint">On this page</span>
			{#each sections as s (s.id)}
				<a
					href="#{s.id}"
					aria-current={active === s.id ? 'true' : undefined}
					class="flex h-7 items-center rounded-md px-2 text-sm text-muted outline-none hover:bg-surface-hover hover:text-fg focus-visible:outline-2 focus-visible:outline-focus aria-[current]:bg-surface-active aria-[current]:text-fg"
				>
					{s.label}
				</a>
			{/each}
		</nav>

		<main class="min-w-0 flex-1 pb-24" {@attach trackSections}>
			<div class="flex flex-col gap-2 border-b border-border pt-10 pb-8">
				<h1 class="text-2xl font-semibold tracking-[-0.018em] text-fg">Centrum design system</h1>
				<p class="max-w-2xl text-sm text-muted">
					Every token and component in the UI kit, in all states. Dense, flat, keyboard-first;
					shadows only on popovers and dialogs. Switch themes in the top right or append <code
						class="font-mono text-xs text-fg"
					>
						?theme=dark
					</code>. Example data on this page is fixture data for review only.
				</p>
			</div>
			<Foundations />
			<Buttons />
			<Forms />
			<Overlays />
			<Display />
			<Lists />
			<Domain />
			<Content />
			<Keyboard />
		</main>
	</div>
</div>
