use git::github::{Mergeable, Outcome, Pr, PrState, Review, Thread};

/// One row of the Conversation; indexes point into the PR's lists.
#[derive(Debug, PartialEq)]
pub(crate) enum Entry {
    Opened,
    /// Commits pushed with nothing said between them.
    Commits(Vec<usize>),
    /// A review, with the threads it opened.
    Review {
        at: usize,
        threads: Vec<usize>,
    },
    Note(usize),
    /// A thread whose review isn't among those fetched.
    Thread(usize),
    /// A failed check, by its index in the runs.
    Check(usize),
    Conflict,
    /// Merged or closed.
    Ended,
}

fn opened_in(t: &Thread) -> Option<&str> {
    t.comments.first()?.review.as_deref()
}

/// Oldest first. Failed checks and a conflict go last, as GitHub doesn't date them. A review with neither a body nor a thread is left out:
/// replying in a thread submits one.
pub(crate) fn timeline(pr: &Pr) -> Vec<Entry> {
    let mut entries: Vec<(u64, Entry)> = Vec::new();
    if pr.opened > 0 {
        entries.push((pr.opened, Entry::Opened));
    }
    for (at, r) in pr.submitted.iter().enumerate() {
        let threads: Vec<usize> = (0..pr.threads.len()).filter(|&i| opened_in(&pr.threads[i]) == Some(r.id.as_str())).collect();
        if !r.body.trim().is_empty() || !threads.is_empty() || matches!(r.verdict, Review::Approved | Review::ChangesRequested) {
            entries.push((r.at, Entry::Review { at, threads }));
        }
    }
    entries.extend(pr.notes.iter().enumerate().map(|(i, n)| (n.at, Entry::Note(i))));
    for (i, t) in pr.threads.iter().enumerate() {
        if !opened_in(t).is_some_and(|id| pr.submitted.iter().any(|r| r.id == id)) {
            entries.push((t.comments.first().map_or(0, |c| c.at), Entry::Thread(i)));
        }
    }
    entries.extend(pr.commits.iter().enumerate().map(|(i, c)| (c.at, Entry::Commits(vec![i]))));
    entries.sort_by_key(|(at, _)| *at);
    let mut rows: Vec<Entry> = Vec::new();
    for (_, e) in entries {
        match (rows.last_mut(), e) {
            (Some(Entry::Commits(run)), Entry::Commits(next)) => run.extend(next),
            (_, e) => rows.push(e),
        }
    }
    match pr.state {
        PrState::Open => {
            rows.extend(pr.runs.iter().enumerate().filter(|(_, c)| c.outcome == Outcome::Failed).map(|(i, _)| Entry::Check(i)));
            rows.extend((pr.mergeable == Mergeable::Conflicting).then_some(Entry::Conflict));
        }
        PrState::Merged | PrState::Closed => rows.push(Entry::Ended),
    }
    rows
}

/// What the Conversation tab counts: comments on the PR, review bodies, and every comment in a thread.
pub(crate) fn said(pr: &Pr) -> usize {
    pr.notes.len() + pr.submitted.iter().filter(|r| !r.body.trim().is_empty()).count() + pr.threads.iter().map(|t| t.comments.len()).sum::<usize>()
}

#[cfg(test)]
mod tests {
    use super::{Entry, said, timeline};
    use git::github::{Check, Comment, Mergeable, Note, Outcome, Pr, PrCommit, PrState, Review, Submitted, Thread};

    fn thread(id: &str, review: Option<&str>, at: u64, resolved: bool) -> Thread {
        let c = Comment { review: review.map(str::to_string), at, ..Comment::default() };
        Thread { id: id.into(), resolved, comments: vec![c], ..Thread::default() }
    }

    fn review(id: &str, body: &str, at: u64) -> Submitted {
        Submitted { id: id.into(), body: body.into(), at, ..Submitted::default() }
    }

    fn commit(at: u64) -> PrCommit {
        PrCommit { at, ..PrCommit::default() }
    }

    fn pr() -> Pr {
        Pr {
            submitted: vec![review("R1", "One note", 10), review("R2", "", 30), review("R3", "", 40)],
            threads: vec![thread("T1", Some("R1"), 10, false), thread("T2", Some("R2"), 30, true), thread("T3", Some("gone"), 5, false)],
            notes: vec![Note { body: "Question".into(), at: 20, ..Note::default() }],
            ..Pr::default()
        }
    }

    #[test]
    fn reviews_and_comments_run_oldest_first_with_every_thread_under_the_review_that_opened_it() {
        assert_eq!(timeline(&pr()), [Entry::Thread(2), Entry::Review { at: 0, threads: vec![0] }, Entry::Note(0), Entry::Review { at: 1, threads: vec![1] }]);
    }

    #[test]
    fn a_review_that_only_commented_with_nothing_shown_is_left_out_but_a_verdict_stays() {
        let mut pr = pr();
        pr.submitted.push(review("R4", "", 50));
        pr.submitted[2].verdict = Review::Approved;
        assert_eq!(timeline(&pr)[4..], [Entry::Review { at: 2, threads: vec![] }]);
    }

    #[test]
    fn the_opening_comes_first_and_commits_pushed_together_share_a_row() {
        let mut pr = pr();
        pr.opened = 1;
        pr.commits = vec![commit(2), commit(3), commit(25), commit(45)];
        assert_eq!(
            timeline(&pr),
            [
                Entry::Opened,
                Entry::Commits(vec![0, 1]),
                Entry::Thread(2),
                Entry::Review { at: 0, threads: vec![0] },
                Entry::Note(0),
                Entry::Commits(vec![2]),
                Entry::Review { at: 1, threads: vec![1] },
                Entry::Commits(vec![3]),
            ]
        );
    }

    #[test]
    fn an_open_pr_ends_with_its_failed_checks_then_the_conflict() {
        let run = |name: &str, outcome| Check { name: name.into(), outcome, url: String::new() };
        let pr = Pr { runs: vec![run("lint", Outcome::Passed), run("test", Outcome::Failed)], mergeable: Mergeable::Conflicting, ..Pr::default() };
        assert_eq!(timeline(&pr), [Entry::Check(1), Entry::Conflict]);
    }

    #[test]
    fn a_merged_or_closed_pr_ends_with_how_it_ended_and_nothing_holding_it_back() {
        let failed = vec![Check { name: "test".into(), outcome: Outcome::Failed, url: String::new() }];
        for state in [PrState::Merged, PrState::Closed] {
            let pr = Pr { state, runs: failed.clone(), mergeable: Mergeable::Conflicting, ..Pr::default() };
            assert_eq!(timeline(&pr), [Entry::Ended]);
        }
    }

    #[test]
    fn the_tab_counts_comments_review_bodies_and_thread_comments() {
        assert_eq!(said(&pr()), 1 + 1 + 3);
        assert_eq!(said(&Pr::default()), 0);
    }
}
