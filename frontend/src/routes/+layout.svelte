<script lang="ts">
	import '../app.css';
	import { setLucideProps } from '@lucide/svelte/context';
	import { Tooltip } from 'bits-ui';
	import { Toaster } from '$lib/components/ui/toast';
	import KeyboardRoot from '$lib/keyboard/KeyboardRoot.svelte';
	import { theme } from '$lib/stores/theme.svelte';

	let { children } = $props();

	// 16 px icons with a slightly lighter stroke everywhere (override per icon with class/size).
	setLucideProps({ size: 16, strokeWidth: 1.75 });

	// Keep <html data-theme> in sync with the preference and the OS setting.
	$effect(() => theme.apply());
</script>

<Tooltip.Provider delayDuration={500} skipDelayDuration={300}>
	{@render children()}
	<KeyboardRoot />
	<Toaster />
</Tooltip.Provider>
