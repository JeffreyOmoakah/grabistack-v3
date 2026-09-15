// Realistic demo data used when the Go API is unreachable (demo mode).
// Shapes match web/src/lib/types.ts exactly.
//
// The study-planner report below is REAL pipeline output: captured from the
// live end-to-end run against FetchLayer + the scoring LLM
// (docs/design/phase-2-3/e2e-report-sample.json). Comments, authors,
// subreddits, permalinks, and scores are actual Reddit data pulled during
// that run; long comment bodies are trimmed for display.

import type {
  ComparisonResponse,
  ListResponse,
  Me,
  PublicReport,
  ValidationStatusResponse,
} from "./types";

export const mockMe: Me = {
  id: "user_demo",
  email: "founder@demo.dev",
};

export const mockReport: PublicReport = {
  validation_id: "val_demo1",
  idea: "AI study planner for university students",
  demand_signal: "Moderate",
  total_discussions: 34,
  created_at: "2026-09-15T03:38:28Z",
  evidence_clusters: [
    {
      category: "pain",
      label: "Pain",
      count: 2,
      comments: [
        {
          body: "Notion has a lot of planners and grade spreadsheets that are fairly easy to use and tweak, and some have elements that automatically put the assignments onto calendars… I don't trust AI to do stuff, so I'll set apart an hour or so to just get everything documented. I also like having a physical planner on me to write down any changes!",
          author: "Remote_Passage_5820",
          subreddit: "uoguelph",
          permalink:
            "https://www.reddit.com/r/uoguelph/comments/1wclvqn/tired_of_extracting_every_due_date_and/p8zh50q/",
          score: 5,
        },
        {
          body: "the single-task focus is so underrated, every planner i've ever tried gets abandoned the second i scroll past today and see the mountain of stuff i'm already behind on. the deterministic scheduling is clever too, i bet schools would actually trust this more since they can verify the logic instead of just vibing with whatever an ai spits out.",
          author: "vicious_verification",
          subreddit: "SideProject",
          permalink:
            "https://www.reddit.com/r/SideProject/comments/1vvl8pn/i_built_a_study_planner_that_only_ever_shows_you/p59zr02/",
          score: 1,
        },
      ],
    },
    {
      category: "request",
      label: "Request",
      count: 16,
      comments: [
        {
          body: "If anyone has tips on how to transition my assignment tracker template to another account relatively easily, please let me know! The entire thing is on a Google Account linked to my alumni email and I don't think it will be quite as easy as transferring ownership.",
          author: "alaina-b",
          subreddit: "Purdue",
          permalink:
            "https://www.reddit.com/r/Purdue/comments/1vfiovo/purdue_removing_alumni_emails_as_of_nov_1st_2026/p1qfrw5/",
          score: 7,
        },
        {
          body: "I always used a Google Calendar and the grade/assignment tracker from the library website.",
          author: "helpfulstu",
          subreddit: "uoguelph",
          permalink:
            "https://www.reddit.com/r/uoguelph/comments/1vwnhh7/what_do_people_use_to_track_their_courses/p5kp5tc/",
          score: 6,
        },
        {
          body: "The assignment tracker I make is a spreadsheet of every assignment I have scheduled for the semester, organized based on what's due first. Each assignment is highlighted with a color that corresponds to the class. Weekly, I put anything that has a date-specific deadline; daily, I have a time-blocking schedule and a running to-do list.",
          author: "anci_b",
          subreddit: "filofax",
          permalink:
            "https://www.reddit.com/r/filofax/comments/1uzcv4x/decided_to_just_throw_in_the_towel_replaced_my/oy6vxk6/",
          score: 6,
        },
        {
          body: "I just drop everything onto Google Calendar, and use a Google Sheet as an assignment tracker! There are a lot of free templates online for the tracker, so you can choose one that best suits you.",
          author: "cerejadccident",
          subreddit: "uoguelph",
          permalink:
            "https://www.reddit.com/r/uoguelph/comments/1w5xg1t/any_planning_apps/p7jq3zr/",
          score: 4,
        },
        {
          body: "Just use Notion — I have my assignment tracker per course, a calendar, and a design adapted to me.",
          author: "kitsune09",
          subreddit: "studentsph",
          permalink:
            "https://www.reddit.com/r/studentsph/comments/1w2d7vl/lf_a_good_task_tracker_for_studies_and_orgs/p6vx7q6/",
          score: 2,
        },
      ],
    },
    {
      category: "awareness",
      label: "Awareness",
      count: 2,
      comments: [
        {
          body: "totally agree with all ur points, this system is such a joke. but as for the calendar planning i used a tool another student made and it was very helpful. it looks just like webreg too!",
          author: "bra1ndeadb1tch",
          subreddit: "UCSD",
          permalink:
            "https://www.reddit.com/r/UCSD/comments/1vca87l/bro_they_have_to_be_trolling_with_this/p0zvnyp/",
          score: 30,
        },
        {
          body: "It shows how much time you have till the exam and how much study you have done. The app also has an AI-based study planner (actually a calendar schedule) which does the planning till your target day.",
          author: "Lazybyte_labs",
          subreddit: "study",
          permalink:
            "https://www.reddit.com/r/study/comments/1wfdw09/what_ai_you_use_for_study/p9plgrn/",
          score: 0,
        },
      ],
    },
  ],
  ai_summary:
    "The evidence shows that university students actively use and discuss assignment trackers and planners, primarily built on Google Sheets, Notion, or custom templates. Many users seek better integration, easier migration between accounts, and more focused task management to avoid overwhelm. A few comments mention existing tools that resemble web registration systems, indicating a desire for a more streamlined, academic-specific interface. While the volume of discussion is moderate, the recurring pain points suggest a niche but potentially sizable market for an AI-enhanced study planner.",
  verdict: "Worth investigating — a focused scheduling wedge in a crowded planner market",
  key_findings: [
    "Students rely on spreadsheets and Notion for tracking assignments and grades",
    "They struggle with account migration and maintaining focus amid many tasks",
    "There is interest in tools that integrate scheduling with academic calendars",
  ],
  spending_evidence: [],
  pain_points: [
    "\"single-task focus is so underrated, every planner i've ever tried gets abandoned the second i scroll past today\"",
    "\"I always used a Google Calendar and the grade/assignment tracker from the library website\"",
  ],
};

export const mockStatusCompleted: ValidationStatusResponse = {
  id: "val_demo1",
  status: "completed",
  step: "complete",
  created_at: "2026-09-15T03:38:28Z",
};

export const mockDashboard: ListResponse = {
  total: 4,
  page: 1,
  per_page: 20,
  total_pages: 1,
  validations: [
    {
      id: "val_demo1",
      idea: "AI study planner for university students",
      status: "completed",
      demand_signal: "Moderate",
      report_url: "/reports/val_demo1",
      created_at: "2026-09-15T03:38:28Z",
    },
    {
      id: "val_demo2",
      idea: "Slack standup bot that reads Linear tickets",
      status: "completed",
      demand_signal: "Moderate",
      report_url: "/reports/val_demo2",
      created_at: "2026-09-03T15:40:00Z",
    },
    {
      id: "val_demo3",
      idea: "Carbon tracking API for freight companies",
      status: "failed",
      report_url: "/reports/val_demo3",
      created_at: "2026-09-02T11:05:00Z",
    },
    {
      id: "val_demo4",
      idea: "Notion-based investor update generator",
      status: "processing",
      report_url: "/reports/val_demo4",
      created_at: "2026-09-05T08:30:00Z",
    },
  ],
};

export const mockComparison: ComparisonResponse = {
  id: "cmp_demo1",
  status: "completed",
  created_at: "2026-09-15T04:20:00Z",
  validation_a: {
    id: "val_demo1",
    idea: "AI study planner for university students",
    demand_signal: "Moderate",
    verdict: "Worth investigating",
    total_scored: 34,
    spending_count: 0,
    pain_count: 2,
  },
  validation_b: {
    id: "val_demo2",
    idea: "Slack standup bot that reads Linear tickets",
    demand_signal: "Moderate",
    verdict: "Market exists",
    total_scored: 19,
    spending_count: 2,
    pain_count: 6,
  },
  diff: {
    stronger_demand: "tie",
    more_spending: "validation_b",
    more_pain: "validation_b",
    overall_winner: "validation_b",
    summary:
      "The study planner pulls 1.8x the scored discussion (34 vs 19) and a 16-comment request cluster, but the standup bot holds every money signal: 2 spending mentions to zero and 3x the pain volume. Demand is a tie on signal strength, so the axes break toward the bot — discussion volume without spending language reads as a nice-to-have, while the bot's complaints name current tools and their costs.",
  },
};
