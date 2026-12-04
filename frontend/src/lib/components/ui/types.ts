import type { LucideProps } from '@lucide/svelte';
import type { Component } from 'svelte';

/**
 * Icon component type used by every `icon` prop. Lucide icons
 * (`import { Bot } from '@lucide/svelte'`) satisfy it directly; custom icons should
 * accept the same props (SVG attributes + size/strokeWidth).
 */
export type IconComponent = Component<LucideProps>;

export type Size = 'sm' | 'md';
