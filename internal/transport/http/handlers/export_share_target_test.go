package handlers

func (h *ItemHandler) SetShareBodyLimit(n int64) {
	h.shareBodyBytes = n
}
