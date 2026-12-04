/**
 * Tabs (bits-ui Tabs). Two looks, chosen on the list:
 *
 *   import * as Tabs from '$lib/components/ui/tabs';
 *
 *   <Tabs.Root bind:value={tab}>
 *     <Tabs.List variant="underline">
 *       <Tabs.Trigger value="messages" count={42}>Messages</Tabs.Trigger>
 *       <Tabs.Trigger value="activity">Activity</Tabs.Trigger>
 *     </Tabs.List>
 *     <Tabs.Content value="messages">…</Tabs.Content>
 *   </Tabs.Root>
 */
import { Tabs } from 'bits-ui';
import List from './TabsList.svelte';
import Trigger from './TabsTrigger.svelte';
import Content from './TabsContent.svelte';

const Root = Tabs.Root;

export { Root, List, Trigger, Content };
