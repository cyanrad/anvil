import type { Project } from '../bindings/cardivore/internal/store/models.js';

const MAX_RESULTS = 4;

// Scores how closely candidate matches a single query token (higher is closer, -1 = no match).
function scoreToken(candidate: string, token: string): number {
  if (!token) return 0;

  // Contiguous substring match beats scattered subsequence matches.
  const idx = candidate.indexOf(token);
  if (idx !== -1) {
    let score = 200;
    if (candidate === token) score += 120;
    else if (idx === 0) score += 60;
    else if (/[\s\-_./\\]/.test(candidate[idx - 1])) score += 35;
    // Prefer earlier position and tighter overall length match.
    score -= idx * 0.5 + (candidate.length - token.length) * 0.25;
    return score;
  }

  // Fallback: fragmented character subsequence (every char appears in order).
  let qi = 0;
  let streak = 0;
  let score = 60;
  let lastMatch = -1;

  for (let ci = 0; ci < candidate.length && qi < token.length; ci++) {
    if (candidate[ci] === token[qi]) {
      streak += 1;
      score += 8 + streak * 4;
      if (ci === 0 || /[\s\-_./\\]/.test(candidate[ci - 1])) score += 10;
      if (lastMatch !== -1) score -= (ci - lastMatch - 1) * 1.5;
      lastMatch = ci;
      qi += 1;
    } else {
      streak = 0;
    }
  }

  if (qi < token.length) return -1;
  return score - (candidate.length - token.length) * 0.15;
}

function scoreTarget(target: string, tokens: string[]): number {
  const normalized = target.toLowerCase();
  let total = 0;
  for (const token of tokens) {
    const s = scoreToken(normalized, token);
    if (s < 0) return -1;
    total += s;
  }
  return total;
}

// Returns up to 4 most recent projects when query is empty, or up to 4 closest fragmented matches.
export function searchProjects(projects: Project[], rawQuery: string, limit = MAX_RESULTS): Project[] {
  const query = rawQuery.trim().toLowerCase();
  if (!query) return projects.slice(0, limit);

  const tokens = query.split(/\s+/).filter(Boolean);
  const ranked: { project: Project; score: number; index: number }[] = [];

  for (let i = 0; i < projects.length; i++) {
    const project = projects[i];
    const nameScore = scoreTarget(project.name, tokens);
    const folderName = project.folder.replace(/[\\/]+$/, '').split(/[\\/]/).pop() ?? '';
    const folderScore = folderName ? scoreTarget(folderName, tokens) - 40 : -1;
    const best = Math.max(nameScore, folderScore);
    if (best >= 0) {
      ranked.push({ project, score: best, index: i });
    }
  }

  ranked.sort((a, b) => b.score - a.score || a.index - b.index);
  return ranked.slice(0, limit).map((item) => item.project);
}
