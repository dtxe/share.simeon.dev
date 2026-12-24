import { request } from './api'

export interface TokenSettings {
  label: string
  access: 'manage' | 'read'
  allowDelete: boolean
  lifetime: '1h' | '30d' | '90d' | '365d'
}

export interface AgentToken extends Omit<TokenSettings, 'lifetime'> {
  id: string
  lastFour: string
  createdAt: string
  expiresAt: string
  lastUsedAt: string | null
  status: 'active' | 'revoked' | 'expired'
}

export interface IssuedToken {
  metadata: AgentToken
  token: string
}

const path = '/me/agent-tokens'
export const agentTokens = {
  list: () => request<AgentToken[]>(path, { cache: 'no-store' }),
  create: (settings: TokenSettings) => request<IssuedToken>(path, {
    method: 'POST', body: JSON.stringify(settings), cache: 'no-store',
  }),
  revoke: (id: string) => request<void>(path + '/' + encodeURIComponent(id), { method: 'DELETE' }),
}
