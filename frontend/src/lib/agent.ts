export function agentGuideURL(): string {
  return new URL('/agent.md', window.location.origin).href
}
