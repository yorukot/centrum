/**
 * Known models, offered by the Model field's menu (provider → model → thinking level). The
 * field stays free text: this list only saves typing, and nothing checks a model against it.
 * Edit it as models ship; IDs are the providers' API names.
 */
export interface ModelChoice {
	id: string;
	name: string;
	/** Thinking or effort levels the harness can set; the menu adds them in parentheses. */
	levels?: readonly string[];
}

export interface ModelProvider {
	name: string;
	models: readonly ModelChoice[];
}

const CLAUDE_EFFORT = ['low', 'medium', 'high', 'xhigh', 'max'];
const OPENAI_EFFORT = ['low', 'medium', 'high', 'xhigh'];
const GEMINI_THINKING = ['low', 'medium', 'high'];

export const MODEL_PROVIDERS: readonly ModelProvider[] = [
	{
		name: 'Claude',
		models: [
			{ id: 'claude-fable-5-2', name: 'Fable 5.2', levels: CLAUDE_EFFORT },
			{ id: 'claude-opus-5-5', name: 'Opus 5.5', levels: CLAUDE_EFFORT },
			{ id: 'claude-sonnet-5-5', name: 'Sonnet 5.5', levels: CLAUDE_EFFORT },
			{ id: 'claude-haiku-5-5', name: 'Haiku 5.5', levels: CLAUDE_EFFORT },
			{ id: 'claude-opus-5', name: 'Opus 5', levels: CLAUDE_EFFORT },
			{ id: 'claude-sonnet-5', name: 'Sonnet 5', levels: CLAUDE_EFFORT }
		]
	},
	{
		name: 'GPT',
		models: [
			{ id: 'gpt-5.6-sol', name: 'GPT-5.6 Sol', levels: OPENAI_EFFORT },
			{ id: 'gpt-5.6-terra', name: 'GPT-5.6 Terra', levels: OPENAI_EFFORT },
			{ id: 'gpt-5.6-luna', name: 'GPT-5.6 Luna', levels: OPENAI_EFFORT },
			{ id: 'gpt-5.5', name: 'GPT-5.5', levels: OPENAI_EFFORT }
		]
	},
	{
		name: 'Gemini',
		models: [
			{ id: 'gemini-3.5-flash', name: 'Gemini 3.5 Flash', levels: GEMINI_THINKING },
			{ id: 'gemini-3.1-pro', name: 'Gemini 3.1 Pro', levels: GEMINI_THINKING }
		]
	},
	{
		name: 'GLM',
		models: [
			{ id: 'glm-5.4', name: 'GLM-5.4' },
			{ id: 'glm-5.3', name: 'GLM-5.3' },
			{ id: 'glm-5.2', name: 'GLM-5.2' },
			{ id: 'glm-5.1', name: 'GLM-5.1' }
		]
	},
	{
		name: 'Kimi',
		models: [
			{ id: 'kimi-k3.1-pro', name: 'Kimi K3.1 Pro' },
			{ id: 'kimi-k2.7-code', name: 'Kimi K2.7 Code' },
			{ id: 'kimi-k2.6', name: 'Kimi K2.6' }
		]
	},
	{
		name: 'DeepSeek',
		models: [
			{ id: 'deepseek-v4-pro', name: 'DeepSeek V4 Pro' },
			{ id: 'deepseek-v4-flash', name: 'DeepSeek V4 Flash' }
		]
	},
	{
		name: 'Qwen',
		models: [
			{ id: 'qwen4-max', name: 'Qwen4 Max' },
			{ id: 'qwen3.6-plus', name: 'Qwen3.6 Plus' },
			{ id: 'qwen3-coder-next', name: 'Qwen3 Coder Next' }
		]
	},
	{
		name: 'MiniMax',
		models: [
			{ id: 'MiniMax-M3', name: 'MiniMax M3' },
			{ id: 'MiniMax-M3.1-Flash', name: 'MiniMax M3.1 Flash' }
		]
	},
	{
		name: 'Xiaomi MiMo',
		models: [
			{ id: 'mimo-v2.6-pro', name: 'MiMo V2.6 Pro' },
			{ id: 'mimo-v2.6-flash', name: 'MiMo V2.6 Flash' }
		]
	},
	{
		name: 'Grok',
		models: [
			{ id: 'grok-4.7', name: 'Grok 4.7' },
			{ id: 'grok-4.6', name: 'Grok 4.6' },
			{ id: 'grok-code-fast-1', name: 'Grok Code Fast 1' }
		]
	},
	{
		name: 'Doubao Seed',
		models: [
			{ id: 'doubao-seed-2.1-pro', name: 'Seed 2.1 Pro' },
			{ id: 'doubao-seed-2.0-code', name: 'Seed 2.0 Code' }
		]
	},
	{
		name: 'Mistral',
		models: [
			{ id: 'devstral-2512', name: 'Devstral 2' },
			{ id: 'devstral-small-2512', name: 'Devstral Small 2' }
		]
	}
];

/** The Model field's value for a model at a level: `gpt-5.6-sol (xhigh)`, or the bare ID. */
export function modelValue(id: string, level?: string): string {
	return level ? `${id} (${level})` : id;
}
