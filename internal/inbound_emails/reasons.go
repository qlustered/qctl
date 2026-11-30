package inbound_emails //nolint:revive // Established package-path style in this repo.

// reasonDescriptions holds one sentence per atlas InboundEmailReason code.
var reasonDescriptions = map[string]string{
	"submitted":                  "the data attachment was stored and published to the cloud source",
	"virus":                      "the virus scan verdict was FAIL, so the message was not read",
	"not_authorized":             "the From address is not an assigned external sender of an enabled intake at the recipient address, or the From header holds no single address",
	"address_retired":            "the recipient is an intake address that has been replaced; an authenticated sender is answered with the current address",
	"auth_failed":                "the sender could not be authenticated (DMARC, or aligned SPF or DKIM), so its data files were stored and held for a decision",
	"multiple_data_files":        "the email carried more than one data file, so each was stored and held for a decision",
	"message_too_large":          "the raw message is over the size limit, so it was not read and nothing was loaded",
	"attachment_too_large":       "nothing was loaded: an attachment was over the size limit",
	"cloud_link_only":            "nothing was loaded: the email carried cloud-storage links instead of an attached data file",
	"no_data_file":               "nothing was loaded: the email carried no data file",
	"unsupported_attachment":     "nothing was loaded: the attachments were empty, unnamed, of an unsupported type or unreadable",
	"raw_missing":                "the stored raw message was missing when processing read it",
	"submission_refused":         "the server refused to store a data attachment; last error holds the HTTP status",
	"publish_refused":            "the server refused to publish the stored file; last error holds the HTTP status",
	"publish_deferred_exhausted": "the stored file was never published: another active job held its key on every attempt",
	"attempts_exhausted":         "processing failed on every allowed attempt; last error holds the latest failure",
	"retention_elapsed":          "the email was still unprocessed when its raw message's retention window ended",
	"comment_posted":             "the email was a reply to a comment notification and was posted as a comment",
	"reply_token_unknown":        "the recipient is a comment-reply address whose token is unknown",
	"reply_sender_refused":       "the comment reply's From address is not the notified user's, or the sender could not be authenticated",
	"reply_suppressed":           "the comment reply looked automatic (an auto-reply, bulk or mailing-list mail), so it was not posted",
	"reply_token_expired":        "the comment-reply address had expired",
	"reply_thread_resolved":      "the comment thread the reply answers is resolved",
	"reply_access_lost":          "the replying user can no longer comment on that thread",
	"reply_empty":                "the comment reply had no text",
	"nil_recorded":               "the sender replied NIL to a deadline notice and a nil return was recorded",
	"demo_terms_not_accepted":    "the sender has not accepted the current demo terms",
}

// ReasonDescription returns a plain-language sentence for an inbound email's
// reason code, and false for a code it does not know.
func ReasonDescription(code string) (string, bool) {
	description, ok := reasonDescriptions[code]
	return description, ok
}
