import type { BranchInfo } from '../bindings/cardivore/internal/git/models.js';
import {
  checksStateMeta,
  detectHighlightLang,
  diffStatBlocks,
  fileStatusMeta,
  filterBranches,
  formatBytes,
  isSamePath,
  prStateMeta,
  sanitizeBranchInput,
  selectRecentBranches,
  workflowRunMeta,
} from './gitMeta.ts';

const eq = <T>(actual: T, expected: T, label: string): void => {
  const a = JSON.stringify(actual);
  const b = JSON.stringify(expected);
  if (a !== b) {
    throw new Error(`${label}: expected ${b}, got ${a}`);
  }
};

// sanitizeBranchInput
eq(sanitizeBranchInput('  feat/My Feature!! '), 'feat/My-Feature', 'sanitize branch spaces & symbols');
eq(sanitizeBranchInput('--fix--bug--'), 'fix-bug', 'sanitize leading/trailing dashes');

// filterBranches splits local & remote and filters by name or subject
const sampleBranches: BranchInfo[] = [
  {
    name: 'main',
    shortName: 'main',
    isCurrent: true,
    isRemote: false,
    remote: '',
    upstream: 'origin/main',
    ahead: 1,
    behind: 0,
    commitSha: 'abc1234',
    commitSubject: 'Init project',
    commitDate: '1 hour ago',
    worktreePath: '/repo',
  },
  {
    name: 'feat/github-ui',
    shortName: 'feat/github-ui',
    isCurrent: false,
    isRemote: false,
    remote: '',
    upstream: '',
    ahead: 0,
    behind: 0,
    commitSha: 'def5678',
    commitSubject: 'Add PR viewer',
    commitDate: '5 minutes ago',
    worktreePath: '',
  },
  {
    name: 'origin/main',
    shortName: 'origin/main',
    isCurrent: false,
    isRemote: true,
    remote: 'origin',
    upstream: '',
    ahead: 0,
    behind: 0,
    commitSha: 'abc1234',
    commitSubject: 'Init project',
    commitDate: '1 hour ago',
    worktreePath: '',
  },
];

const all = filterBranches(sampleBranches, '');
eq(all.local.length, 2, 'all local count');
eq(all.remote.length, 1, 'all remote count');

const filtered = filterBranches(sampleBranches, 'pr viewer');
eq(filtered.local.map((b) => b.name), ['feat/github-ui'], 'filter by commit subject');
eq(filtered.remote.length, 0, 'remote filtered out');

// selectRecentBranches returns 3 most recent non-current branches when empty, and searches all when non-empty
const manyBranches: BranchInfo[] = [
  ...sampleBranches,
  {
    name: 'fix/alpha',
    shortName: 'fix/alpha',
    isCurrent: false,
    isRemote: false,
    remote: '',
    upstream: '',
    ahead: 0,
    behind: 0,
    commitSha: '1111111',
    commitSubject: 'Alpha fix',
    commitDate: '2 minutes ago',
    worktreePath: '',
  },
  {
    name: 'feat/beta',
    shortName: 'feat/beta',
    isCurrent: false,
    isRemote: false,
    remote: '',
    upstream: '',
    ahead: 0,
    behind: 0,
    commitSha: '2222222',
    commitSubject: 'Beta feature',
    commitDate: '3 minutes ago',
    worktreePath: '',
  },
  {
    name: 'chore/gamma',
    shortName: 'chore/gamma',
    isCurrent: false,
    isRemote: false,
    remote: '',
    upstream: '',
    ahead: 0,
    behind: 0,
    commitSha: '3333333',
    commitSubject: 'Gamma cleanup',
    commitDate: '4 minutes ago',
    worktreePath: '',
  },
  {
    name: 'origin/release-v2',
    shortName: 'origin/release-v2',
    isCurrent: false,
    isRemote: true,
    remote: 'origin',
    upstream: '',
    ahead: 0,
    behind: 0,
    commitSha: '4444444',
    commitSubject: 'Release v2',
    commitDate: '1 day ago',
    worktreePath: '',
  },
];

const recentThree = selectRecentBranches(manyBranches, 'main', '', 3);
eq(
  recentThree.local.map((b) => b.name),
  ['feat/github-ui', 'fix/alpha', 'feat/beta'],
  'top 3 recent local branches excluding current',
);
eq(recentThree.remote.length, 0, 'no remote needed when 3 local exist');

const recentFill = selectRecentBranches(
  [sampleBranches[0], sampleBranches[2], manyBranches[6]],
  'main',
  '',
  3,
);
eq(recentFill.local.length, 0, 'no other local branches');
eq(
  recentFill.remote.map((b) => b.name),
  ['origin/release-v2'],
  'remote fills remaining slots while skipping duplicate of current branch',
);

const recentSearch = selectRecentBranches(manyBranches, 'main', 'gamma', 3);
eq(recentSearch.local.map((b) => b.name), ['chore/gamma'], 'typing searches full branch list');

// status & PR & workflow metadata
eq(fileStatusMeta('A').short, 'A', 'added badge');
eq(fileStatusMeta('?').label, 'Untracked', 'untracked badge');
eq(prStateMeta({ state: 'OPEN', isDraft: true }).short, 'DRAFT', 'draft PR badge');
eq(prStateMeta({ state: 'MERGED', isDraft: false }).short, 'MERGED', 'merged PR badge');
eq(checksStateMeta('FAILURE').short, 'FAIL', 'failed checks badge');
eq(workflowRunMeta({ status: 'in_progress', conclusion: '' }).short, 'RUN', 'running workflow badge');
eq(workflowRunMeta({ status: 'completed', conclusion: 'success' }).short, 'PASS', 'passed workflow badge');

// path & formatting helpers
eq(isSamePath('C:\\Repo\\Worktree\\', 'c:/repo/worktree'), true, 'Windows case/slash path equality');
eq(detectHighlightLang('internal/git/viewer.go'), 'go', 'detect go language');
eq(detectHighlightLang('frontend/src/GitView.svelte'), 'xml', 'detect svelte language');
eq(formatBytes(2048), '2.0 KB', 'format KB');
eq(diffStatBlocks(10, 0, 5), ['add', 'add', 'add', 'add', 'add'], 'all add stat blocks');
eq(diffStatBlocks(1, 99, 5), ['add', 'del', 'del', 'del', 'del'], 'mixed stat blocks preserve non-zero add');

console.log('gitMeta tests passed');
