package main

import "testing"

// How the page draws a reply's words where a model's Markdown is a little odd: a link beside other marks, stars
// that are only stars, code deeper in a list, beside its marker, in a quote or on one line (testdata/web_markdown_test.js).
func TestThePageDrawsOddMarkdown(t *testing.T) { pageAgrees(t, "web_markdown_test.js", nil) }

// What's typed in the chat stays yours, and Session is there as the chat is (testdata/web_chat_page_test.js).
func TestTheChatPageKeepsWhatYouType(t *testing.T) { pageAgrees(t, "web_chat_page_test.js", nil) }
