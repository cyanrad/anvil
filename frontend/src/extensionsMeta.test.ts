import type {
  ExtensionStatus,
  MCPServerInfo,
  ProviderExtensions,
  SkillInfo,
} from '../bindings/cardivore/internal/agent/models.js';
import {
  countByStatus,
  extensionStatusMeta,
  filterMCPs,
  filterSkills,
  summarizeProviderExtensions,
} from './extensionsMeta.ts';

const eq = <T>(actual: T, expected: T, label: string): void => {
  if (actual !== expected) {
    throw new Error(`${label}: expected ${JSON.stringify(expected)}, got ${JSON.stringify(actual)}`);
  }
};

const st = (v: string): ExtensionStatus => v as ExtensionStatus;

const sampleMCPs: MCPServerInfo[] = [
  { name: 'notes', transport: 'stdio', target: 'uv run server.py', source: '~/.claude.json', status: st('error'), detail: 'Connection closed' },
  { name: 'warehouse', transport: 'stdio', target: 'python warehouse.py', source: '~/.claude.json', status: st('active'), detail: 'Connected' },
  { name: 'legacy', transport: 'http', target: 'https://old.local/mcp', source: '~/.claude.json', status: st('disabled'), detail: 'Disabled' },
];

const sampleSkills: SkillInfo[] = [
  { name: 'brainstorming', source: '~/.claude/skills', status: st('error'), detail: 'Missing SKILL.md' },
  { name: 'minimal', description: 'Minimalist mode', source: '~/.claude/skills', status: st('active') },
];

const counts = countByStatus(sampleMCPs);
eq(counts.total, 3, 'total mcps');
eq(counts.active, 1, 'active mcps');
eq(counts.error, 1, 'error mcps');
eq(counts.disabled, 1, 'disabled mcps');

const ext: ProviderExtensions = {
  providerId: 'claude',
  mcps: sampleMCPs,
  skills: sampleSkills,
  fetchedAt: '2026-12-11T00:00:00Z',
};
const summary = summarizeProviderExtensions(ext);
eq(summary.totalErrors, 2, 'totalErrors sums mcps + skills');
eq(summary.skills.active, 1, 'active skills');

eq(filterMCPs(sampleMCPs, '', 'all').length, 3, 'filter all mcps');
eq(filterMCPs(sampleMCPs, '', 'active').length, 1, 'filter active mcps');
eq(filterMCPs(sampleMCPs, '', 'error').length, 1, 'filter error mcps');
eq(filterMCPs(sampleMCPs, 'closed', 'all')[0].name, 'notes', 'search mcps by detail');

eq(filterSkills(sampleSkills, '', 'error')[0].name, 'brainstorming', 'filter error skills');
eq(filterSkills(sampleSkills, 'minimalist', 'active')[0].name, 'minimal', 'search skills by description');

eq(extensionStatusMeta('active').label, 'Active', 'active label');
eq(extensionStatusMeta('error').label, 'Error', 'error label');
eq(extensionStatusMeta('other').label, 'Unchecked', 'fallback label');

console.log('extensionsMeta tests passed');
