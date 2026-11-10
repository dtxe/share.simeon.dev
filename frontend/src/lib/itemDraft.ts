export interface ItemDraft {
  name: string
  priceDollars: string
  focus?: boolean
}

export const EMPTY_ITEM_DRAFT: ItemDraft = { name: '', priceDollars: '' }
