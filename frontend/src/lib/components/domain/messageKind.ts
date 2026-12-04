import { Lightbulb, HandHelping, MessageSquare, OctagonAlert, TrendingUp } from '@lucide/svelte';
import type { MessageKind } from '$lib/types/domain';
import type { IconComponent } from '../ui/types';

export const MESSAGE_KIND_ICON: Record<MessageKind, IconComponent> = {
	discussion: MessageSquare,
	finding: Lightbulb,
	progress: TrendingUp,
	blocker: OctagonAlert,
	request: HandHelping
};
