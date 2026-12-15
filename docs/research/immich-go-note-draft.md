# Draft note to the immich-go maintainer (NOT SENT)

Status: draft only. Not sent, not posted, no issue or comment opened. The owner decides whether,
when and where to send it (a GitHub Discussion on `simulot/immich-go` is the likely place).
Send it **before** any essay that cites these issues is published.

---

Subject: A heads-up before I cite two immich-go issues

Hi simulot,

Thank you for immich-go. It is the tool most people use to leave Google Photos, and I have learnt a
lot about the Takeout format from your docs and issue tracker.

I am writing a small command-line tool, Takeout Receipt, that checks a Google Takeout against a
plain folder of photos after a move and lists anything that did not arrive. It does not import
anything and it does not talk to Immich. It is MIT-licensed and I have not read immich-go's code;
I only read your docs and public issues.

I plan to publish a short essay about why people should check a migration afterwards, whatever
tool they used. It would mention two open issues, and I wanted you to see how before it goes out:

- #1473: files with the same path in two Takeout series being dropped without a warning. I would
  describe it as an open report, with the reporter's numbers.
- #1319: the Asset Tracking Report overstating "pending". I would say plainly that this is a
  counting problem in the summary and that the reporter's import was correct, not lost photos.

The point of the essay is that every importer can miss something, which is why an independent
check helps. It is not a criticism of immich-go. If either issue is already fixed, or you would
like it described differently, please tell me and I will change the text or drop the mention.

Thanks again for your work.

Amir Dallal
