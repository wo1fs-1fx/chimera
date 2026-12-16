package main

// ChatVMC is a chat's visual memory: its switch and where it stands. vmc_chat.go keeps it; the
// ledger itself lives in the chat's folder (under .vmc, hidden, so a model's tools can't change it).
// A chat without it (every chat before this) sends exactly what it always sent.
type ChatVMC struct {
	On      bool   `json:"on"`
	Subject string `json:"subject,omitempty"` // a path in the chat's folder, or "reply-page"
	Kind    string `json:"kind,omitempty"`
	Dir     string `json:"dir,omitempty"` // the ledger's folder, relative to the chat's folder
	Ratchet bool   `json:"ratchet,omitempty"`
	Round   int    `json:"round,omitempty"` // the newest round
}
