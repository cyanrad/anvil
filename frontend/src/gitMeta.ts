import type { BranchInfo, PullRequestSummary, WorkflowRun } from '../bindings/steel/internal/git/models.js';

export interface BadgeMeta {
  label: string;
  short: string;
  color: string;
  bg: string;
}

export const fileStatusMeta = (status: string): BadgeMeta => {
  switch (status.toUpperCase()) {
    case 'A':
      return { label: 'Added', short: 'A', color: '#4ade80', bg: 'rgba(74, 222, 128, 0.14)' };
    case 'D':
      return { label: 'Deleted', short: 'D', color: '#f87171', bg: 'rgba(248, 113, 113, 0.14)' };
    case 'R':
      return { label: 'Renamed', short: 'R', color: '#c084fc', bg: 'rgba(192, 132, 252, 0.14)' };
    case 'C':
      return { label: 'Copied', short: 'C', color: '#38bdf8', bg: 'rgba(56, 189, 248, 0.14)' };
    case 'U':
      return { label: 'Conflict', short: 'U', color: '#fb923c', bg: 'rgba(251, 146, 60, 0.18)' };
    case '?':
      return { label: 'Untracked', short: '?', color: '#38bdf8', bg: 'rgba(56, 189, 248, 0.14)' };
    default:
      return { label: 'Modified', short: 'M', color: '#facc15', bg: 'rgba(250, 204, 21, 0.14)' };
  }
};

export const prStateMeta = (pr: Pick<PullRequestSummary, 'state' | 'isDraft'>): BadgeMeta => {
  const st = (pr.state || '').toUpperCase();
  if (st === 'MERGED') {
    return { label: 'Merged', short: 'MERGED', color: '#c084fc', bg: 'rgba(192, 132, 252, 0.16)' };
  }
  if (st === 'CLOSED') {
    return { label: 'Closed', short: 'CLOSED', color: '#f87171', bg: 'rgba(248, 113, 113, 0.16)' };
  }
  if (pr.isDraft) {
    return { label: 'Draft', short: 'DRAFT', color: '#a1a1aa', bg: 'rgba(161, 161, 170, 0.16)' };
  }
  return { label: 'Open', short: 'OPEN', color: '#4ade80', bg: 'rgba(74, 222, 128, 0.16)' };
};

export const checksStateMeta = (state: string): BadgeMeta => {
  switch ((state || '').toUpperCase()) {
    case 'SUCCESS':
      return { label: 'Checks passed', short: 'PASS', color: '#4ade80', bg: 'rgba(74, 222, 128, 0.14)' };
    case 'FAILURE':
      return { label: 'Checks failed', short: 'FAIL', color: '#f87171', bg: 'rgba(248, 113, 113, 0.14)' };
    case 'PENDING':
      return { label: 'Checks running', short: 'RUN', color: '#fbbf24', bg: 'rgba(251, 191, 36, 0.14)' };
    default:
      return { label: 'No checks', short: '—', color: '#71717a', bg: 'rgba(113, 113, 122, 0.12)' };
  }
};

export const workflowRunMeta = (
  run: Pick<WorkflowRun, 'status' | 'conclusion'>,
): BadgeMeta => {
  const st = (run.status || '').toLowerCase();
  const concl = (run.conclusion || '').toLowerCase();
  if (st === 'queued' || st === 'in_progress' || st === 'waiting' || st === 'requested') {
    return { label: 'Running', short: 'RUN', color: '#fbbf24', bg: 'rgba(251, 191, 36, 0.14)' };
  }
  if (concl === 'success') {
    return { label: 'Success', short: 'PASS', color: '#4ade80', bg: 'rgba(74, 222, 128, 0.14)' };
  }
  if (concl === 'failure' || concl === 'timed_out' || concl === 'action_required') {
    return { label: 'Failed', short: 'FAIL', color: '#f87171', bg: 'rgba(248, 113, 113, 0.14)' };
  }
  if (concl === 'cancelled' || concl === 'skipped') {
    return { label: concl, short: concl.slice(0, 4).toUpperCase(), color: '#a1a1aa', bg: 'rgba(161, 161, 170, 0.14)' };
  }
  return { label: st || 'Unknown', short: 'INFO', color: '#a1a1aa', bg: 'rgba(161, 161, 170, 0.14)' };
};

export const filterBranches = (
  branches: readonly BranchInfo[],
  query: string,
): { local: BranchInfo[]; remote: BranchInfo[] } => {
  const q = query.trim().toLowerCase();
  const local: BranchInfo[] = [];
  const remote: BranchInfo[] = [];
  for (const b of branches) {
    if (q && !b.name.toLowerCase().includes(q) && !b.commitSubject.toLowerCase().includes(q)) {
      continue;
    }
    if (b.isRemote) {
      remote.push(b);
    } else {
      local.push(b);
    }
  }
  return { local, remote };
};

export const selectRecentBranches = (
  branches: readonly BranchInfo[],
  currentBranch: string,
  query: string,
  recentLimit = 3,
): { local: BranchInfo[]; remote: BranchInfo[] } => {
  const q = query.trim().toLowerCase();
  if (q !== '') {
    return filterBranches(branches, q);
  }
  const cur = currentBranch.trim();
  const local: BranchInfo[] = [];
  const remote: BranchInfo[] = [];
  const seenNames = new Set<string>();
  if (cur) seenNames.add(cur.toLowerCase());

  for (const b of branches) {
    if (local.length >= recentLimit) break;
    if (b.isRemote) continue;
    if (cur && b.name === cur) continue;
    local.push(b);
    seenNames.add(b.name.toLowerCase());
  }

  const remaining = recentLimit - local.length;
  if (remaining > 0) {
    for (const b of branches) {
      if (remote.length >= remaining) break;
      if (!b.isRemote) continue;
      const bare =
        b.remote && b.name.startsWith(`${b.remote}/`)
          ? b.name.slice(b.remote.length + 1)
          : b.name;
      if (seenNames.has(bare.toLowerCase())) continue;
      remote.push(b);
      seenNames.add(bare.toLowerCase());
    }
  }

  return { local, remote };
};

export const sanitizeBranchInput = (raw: string): string =>
  raw
    .trim()
    .replace(/\s+/g, '-')
    .replace(/[^a-zA-Z0-9._/-]/g, '-')
    .replace(/-{2,}/g, '-')
    .replace(/^[-./]+|[-./]+$/g, '');

export const isSamePath = (a: string | undefined, b: string | undefined): boolean => {
  const na = (a ?? '').trim().replace(/[\\/]+$/, '').replace(/\\/g, '/').toLowerCase();
  const nb = (b ?? '').trim().replace(/[\\/]+$/, '').replace(/\\/g, '/').toLowerCase();
  return na !== '' && na === nb;
};

export const formatCompactTime = (iso: string | undefined): string => {
  if (!iso) return '';
  const ts = Date.parse(iso);
  if (Number.isNaN(ts)) return iso;
  const diffSec = Math.max(0, Math.floor((Date.now() - ts) / 1000));
  if (diffSec < 60) return 'just now';
  const diffMin = Math.floor(diffSec / 60);
  if (diffMin < 60) return `${diffMin}m ago`;
  const diffHr = Math.floor(diffMin / 60);
  if (diffHr < 24) return `${diffHr}h ago`;
  const diffDay = Math.floor(diffHr / 24);
  if (diffDay < 30) return `${diffDay}d ago`;
  const diffMo = Math.floor(diffDay / 30);
  if (diffMo < 12) return `${diffMo}mo ago`;
  return `${Math.floor(diffMo / 12)}y ago`;
};

export const formatBytes = (bytes: number): string => {
  if (!Number.isFinite(bytes) || bytes < 0) return '0 B';
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
};

const EXT_LANG_MAP: Record<string, string> = {
  ts: 'typescript',
  tsx: 'typescript',
  mts: 'typescript',
  cts: 'typescript',
  js: 'javascript',
  jsx: 'javascript',
  mjs: 'javascript',
  cjs: 'javascript',
  svelte: 'xml',
  vue: 'xml',
  html: 'xml',
  htm: 'xml',
  xml: 'xml',
  svg: 'xml',
  css: 'css',
  scss: 'scss',
  less: 'less',
  go: 'go',
  rs: 'rust',
  py: 'python',
  pyi: 'python',
  json: 'json',
  jsonc: 'json',
  yaml: 'yaml',
  yml: 'yaml',
  toml: 'ini',
  ini: 'ini',
  cfg: 'ini',
  conf: 'ini',
  env: 'bash',
  md: 'markdown',
  mdx: 'markdown',
  sh: 'bash',
  bash: 'bash',
  zsh: 'bash',
  ps1: 'powershell',
  psm1: 'powershell',
  bat: 'dos',
  cmd: 'dos',
  sql: 'sql',
  dockerfile: 'dockerfile',
  c: 'c',
  h: 'c',
  cpp: 'cpp',
  cc: 'cpp',
  cxx: 'cpp',
  hpp: 'cpp',
  cs: 'csharp',
  java: 'java',
  kt: 'kotlin',
  kts: 'kotlin',
  swift: 'swift',
  rb: 'ruby',
  php: 'php',
  lua: 'lua',
  r: 'r',
  scala: 'scala',
  dart: 'dart',
  graphql: 'graphql',
  gql: 'graphql',
  proto: 'protobuf',
  diff: 'diff',
  patch: 'diff',
};

export const detectHighlightLang = (filePath: string): string => {
  const base = (filePath.split(/[\\/]/).pop() ?? '').toLowerCase();
  if (base === 'dockerfile' || base.startsWith('dockerfile.')) return 'dockerfile';
  if (base === 'makefile' || base === 'gnumakefile') return 'makefile';
  const dot = base.lastIndexOf('.');
  if (dot < 0) return '';
  const ext = base.slice(dot + 1);
  return EXT_LANG_MAP[ext] ?? '';
};

export const diffStatBlocks = (
  additions: number,
  deletions: number,
  slots = 5,
): ('add' | 'del' | 'neutral')[] => {
  const total = additions + deletions;
  if (total <= 0) return Array.from({ length: slots }, () => 'neutral');
  let addCount = Math.round((additions / total) * slots);
  let delCount = Math.round((deletions / total) * slots);
  if (additions > 0 && addCount === 0) addCount = 1;
  if (deletions > 0 && delCount === 0) delCount = 1;
  while (addCount + delCount > slots) {
    if (addCount >= delCount && addCount > 0) addCount--;
    else if (delCount > 0) delCount--;
  }
  const blocks: ('add' | 'del' | 'neutral')[] = [];
  for (let i = 0; i < addCount; i++) blocks.push('add');
  for (let i = 0; i < delCount; i++) blocks.push('del');
  while (blocks.length < slots) blocks.push('neutral');
  return blocks;
};
