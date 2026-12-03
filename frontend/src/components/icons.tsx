import type { ReactNode } from 'react'

// Small line icons, drawn on a 24-unit grid in the current text color. They are
// decorative: the control that holds one carries the accessible name.

interface IconProps {
  className?: string
}

function Icon({ className = 'size-4', children }: IconProps & { children: ReactNode }) {
  return (
    <svg
      aria-hidden="true"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.75}
      strokeLinecap="round"
      strokeLinejoin="round"
      className={className}
    >
      {children}
    </svg>
  )
}

// SlidersIcon stands for settings.
export function SlidersIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M4 6h9M17 6h3M4 12h3M11 12h9M4 18h11M19 18h1" />
      <circle cx="15" cy="6" r="2" />
      <circle cx="9" cy="12" r="2" />
      <circle cx="17" cy="18" r="2" />
    </Icon>
  )
}

// ExternalIcon marks a link that opens in the browser.
export function ExternalIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M14 4h6v6M20 4l-8.5 8.5M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5" />
    </Icon>
  )
}

// PulseIcon stands for a service's health: GitHub's status page.
export function PulseIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M3 12h4l3-7 4 14 3-7h4" />
    </Icon>
  )
}

// BugIcon stands for reporting a bug.
export function BugIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M9.5 9.5V8a2.5 2.5 0 0 1 5 0v1.5M10.2 6.2 8.5 4.5M13.8 6.2l1.7-1.7" />
      <path d="M8 9.5h8a1 1 0 0 1 1 1V14a5 5 0 0 1-10 0v-3.5a1 1 0 0 1 1-1zM12 12.5V19" />
      <path d="M7 13H4M17 13h3M7.3 10.6 5 9.2M16.7 10.6 19 9.2M7.7 16.5 5 18.5M16.3 16.5l2.7 2" />
    </Icon>
  )
}

// PersonIcon stands in for an account with no login yet.
export function PersonIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="12" cy="9" r="3.5" />
      <path d="M5.5 19.5a6.5 6.5 0 0 1 13 0" />
    </Icon>
  )
}

// PeopleIcon stands for a team: two people, one behind the other.
export function PeopleIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="9.5" cy="9" r="3" />
      <path d="M3.5 19a6 6 0 0 1 12 0M15.5 6.2a3 3 0 0 1 0 5.6M17.5 14.2a6 6 0 0 1 3 4.8" />
    </Icon>
  )
}

// ChevronLeftIcon stands for going back.
export function ChevronLeftIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M15 5l-7 7 7 7" />
    </Icon>
  )
}

// ChevronDownIcon marks a control that opens a menu.
export function ChevronDownIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M7 10l5 5 5-5" />
    </Icon>
  )
}

// PullRequestIcon stands for a pull request: two commits and a branch merging back.
export function PullRequestIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="6" cy="6" r="2.25" />
      <circle cx="6" cy="18" r="2.25" />
      <circle cx="18" cy="18" r="2.25" />
      <path d="M6 8.25v7.5M18 15.75V9.5a3 3 0 0 0-3-3h-4.5M12.5 4l-2.5 2.5 2.5 2.5" />
    </Icon>
  )
}

// WorktreeIcon stands for a worktree: a branch leaving its trunk.
export function WorktreeIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="6" cy="5" r="2.25" />
      <circle cx="6" cy="19" r="2.25" />
      <circle cx="18" cy="7" r="2.25" />
      <path d="M6 7.25v9.5M18 9.25c0 4.25-3.5 6-9.75 7" />
    </Icon>
  )
}

// IssueIcon stands for an issue.
export function IssueIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="12" cy="12" r="8.25" />
      <circle cx="12" cy="12" r="1.75" fill="currentColor" />
    </Icon>
  )
}

// CheckIcon marks something that passed.
export function CheckIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M5 12.5l4.5 4.5L19 7.5" />
    </Icon>
  )
}

// XIcon marks something that failed.
export function XIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M6.5 6.5l11 11M17.5 6.5l-11 11" />
    </Icon>
  )
}

// DotIcon marks something still running.
export function DotIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="12" cy="12" r="4" fill="currentColor" stroke="none" />
    </Icon>
  )
}

// RingIcon marks something absent, such as a commit without checks.
export function RingIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="12" cy="12" r="5" />
    </Icon>
  )
}

// EyeIcon stands for reviews.
export function EyeIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12z" />
      <circle cx="12" cy="12" r="2.75" />
    </Icon>
  )
}

// PencilIcon stands for writing or editing text.
export function PencilIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M15.5 5.5l3 3M4.5 19.5l1-4L16 5a2.1 2.1 0 0 1 3 3L8.5 18.5l-4 1z" />
    </Icon>
  )
}

// CommentIcon stands for comments.
export function CommentIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M6.5 4.5h11a2 2 0 0 1 2 2V14a2 2 0 0 1-2 2H11l-4.5 3.5V16a2 2 0 0 1-2-2V6.5a2 2 0 0 1 2-2z" />
    </Icon>
  )
}

// CommitIcon stands for a pull request's commits: a commit on its line.
export function CommitIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="12" cy="12" r="3.5" />
      <path d="M3.5 12h5M15.5 12h5" />
    </Icon>
  )
}

// TerminalIcon stands for opening a session in the terminal.
export function TerminalIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M5 7.5l4.5 4.5L5 16.5M12.5 16.5H19" />
    </Icon>
  )
}

// PlusIcon stands for adding something.
export function PlusIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M12 5v14M5 12h14" />
    </Icon>
  )
}

// SearchIcon marks a search field.
export function SearchIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="11" cy="11" r="6" />
      <path d="M20 20l-4.5-4.5" />
    </Icon>
  )
}

// MoreIcon opens a menu of further actions.
export function MoreIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="6" cy="12" r="1.25" fill="currentColor" stroke="none" />
      <circle cx="12" cy="12" r="1.25" fill="currentColor" stroke="none" />
      <circle cx="18" cy="12" r="1.25" fill="currentColor" stroke="none" />
    </Icon>
  )
}

// CopyIcon stands for duplicating something.
export function CopyIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <rect x="8.5" y="8.5" width="11" height="11" rx="2" />
      <path d="M15.5 8.5V6.5a2 2 0 0 0-2-2h-7a2 2 0 0 0-2 2v7a2 2 0 0 0 2 2h2" />
    </Icon>
  )
}

// TrashIcon stands for deleting something.
export function TrashIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M4.5 7h15M10 7V5h4v2M6.5 7l1 12a1.5 1.5 0 0 0 1.5 1.5h6a1.5 1.5 0 0 0 1.5-1.5l1-12M10 11v6M14 11v6" />
    </Icon>
  )
}

// ResetIcon stands for restoring an original.
export function ResetIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M4.5 9.5A8 8 0 1 1 4 13M4.5 4.5v5h5" />
    </Icon>
  )
}

// RefreshIcon stands for reading something from GitHub again.
export function RefreshIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M19.5 9.5A8 8 0 1 0 20 13M19.5 4.5v5h-5" />
    </Icon>
  )
}

// StarIcon marks a default.
export function StarIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M12 4.5l2.3 4.7 5.2.75-3.75 3.65.9 5.15L12 16.35l-4.65 2.4.9-5.15L4.5 9.95l5.2-.75z" />
    </Icon>
  )
}

// AlertIcon marks an error or a warning.
export function AlertIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M12 4.5l8.5 15h-17z" />
      <path d="M12 10v4M12 16.75v.25" />
    </Icon>
  )
}

// CircleCheckIcon marks something that checked out fine.
export function CircleCheckIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="12" cy="12" r="8.25" />
      <path d="M8.5 12.25l2.5 2.5 4.5-5" />
    </Icon>
  )
}

// ChevronRightIcon marks a section that opens.
export function ChevronRightIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M10 6l6 6-6 6" />
    </Icon>
  )
}

// DocumentIcon stands for a prompt.
export function DocumentIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M7 3.5h7l4.5 4.5v11a1.5 1.5 0 0 1-1.5 1.5H7a1.5 1.5 0 0 1-1.5-1.5V5A1.5 1.5 0 0 1 7 3.5z" />
      <path d="M14 3.5V8h4.5M9 12.5h6M9 16h4" />
    </Icon>
  )
}

// ClockIcon stands for a snooze.
export function ClockIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="12" cy="12" r="8.5" />
      <path d="M12 7.5V12l3 2" />
    </Icon>
  )
}

// ArchiveIcon stands for dismissing an item out of the inbox.
export function ArchiveIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <rect x="3.5" y="4" width="17" height="4.5" rx="1" />
      <path d="M5 8.5V18a1.5 1.5 0 0 0 1.5 1.5h11A1.5 1.5 0 0 0 19 18V8.5M10 12.5h4" />
    </Icon>
  )
}

// PinIcon stands for pinning an item into the inbox's Pinned group; filled, it marks one
// pinned.
export function PinIcon({ filled = false, ...props }: IconProps & { filled?: boolean }) {
  return (
    <Icon {...props}>
      <path d="M9.5 3.5h5v5L18 13H6l3.5-4.5z" fill={filled ? 'currentColor' : 'none'} />
      <path d="M8 3.5h8M12 13v7.5" />
    </Icon>
  )
}

// ShieldAlertIcon marks files that deserve a closer look before a review or a launch.
export function ShieldAlertIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M12 3.5l7 2.75v5.5c0 4.25-2.85 7.6-7 8.75-4.15-1.15-7-4.5-7-8.75v-5.5z" />
      <path d="M12 8.5v4M12 15.25v.25" />
    </Icon>
  )
}

// ShieldCheckIcon marks files that were checked and found nothing to point out.
export function ShieldCheckIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M12 3.5l7 2.75v5.5c0 4.25-2.85 7.6-7 8.75-4.15-1.15-7-4.5-7-8.75v-5.5z" />
      <path d="M9 12.25l2.25 2.25 4-4.25" />
    </Icon>
  )
}

// PlayIcon stands for running something.
export function PlayIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M7 4.5v15a.5.5 0 0 0 .77.42l11.5-7.5a.5.5 0 0 0 0-.84L7.77 4.08A.5.5 0 0 0 7 4.5Z" />
    </Icon>
  )
}

// TrophyIcon stands for an achievement.
export function TrophyIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M8 4h8v5a4 4 0 0 1-8 0V4ZM8 6H5a3 3 0 0 0 3 4M16 6h3a3 3 0 0 1-3 4M12 13v4M8.5 20h7M10 17h4" />
    </Icon>
  )
}

// SunIcon stands for the light theme.
export function SunIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="12" cy="12" r="4" />
      <path d="M12 2.5v2M12 19.5v2M2.5 12h2M19.5 12h2M5.3 5.3l1.4 1.4M17.3 17.3l1.4 1.4M5.3 18.7l1.4-1.4M17.3 6.7l1.4-1.4" />
    </Icon>
  )
}

// MoonIcon stands for the dark theme.
export function MoonIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M20.5 13.6A8.5 8.5 0 1 1 10.4 3.5a6.6 6.6 0 0 0 10.1 10.1Z" />
    </Icon>
  )
}

// DisplayIcon stands for following the system, as the System theme does.
export function DisplayIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <rect x="3" y="4" width="18" height="12.5" rx="2" />
      <path d="M8.5 20.5h7M12 16.5v4" />
    </Icon>
  )
}

// BellIcon stands for notifications.
export function BellIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M6 16.5V11a6 6 0 0 1 12 0v5.5l1.5 2H4.5z" />
      <path d="M10 20.5a2 2 0 0 0 4 0" />
    </Icon>
  )
}

// GitHubMarkIcon stands for the user's notifications on GitHub: GitHub's mark, Octicons'
// mark-github (MIT License, Copyright GitHub Inc.), drawn unmodified on its own 16-unit
// grid and filled in the current text color, so it pairs with the bell yet never looks
// like it.
export function GitHubMarkIcon({ className = 'size-4' }: IconProps) {
  return (
    <svg aria-hidden="true" viewBox="0 0 16 16" fill="currentColor" className={className}>
      <path d="M6.766 11.328c-2.063-.25-3.516-1.734-3.516-3.656 0-.781.281-1.625.75-2.188-.203-.515-.172-1.609.063-2.062.625-.078 1.468.25 1.968.703.594-.187 1.219-.281 1.985-.281.765 0 1.39.094 1.953.265.484-.437 1.344-.765 1.969-.687.218.422.25 1.515.046 2.047.5.593.766 1.39.766 2.203 0 1.922-1.453 3.375-3.547 3.64.531.344.89 1.094.89 1.954v1.625c0 .468.391.734.86.547C13.781 14.359 16 11.53 16 8.03 16 3.61 12.406 0 7.984 0 3.563 0 0 3.61 0 8.031a7.88 7.88 0 0 0 5.172 7.422c.422.156.828-.125.828-.547v-1.25c-.219.094-.5.156-.75.156-1.031 0-1.64-.562-2.078-1.609-.172-.422-.36-.672-.719-.719-.187-.015-.25-.093-.25-.187 0-.188.313-.328.625-.328.453 0 .844.281 1.25.86.313.452.64.655 1.031.655s.641-.14 1-.5c.266-.265.47-.5.657-.656" />
    </svg>
  )
}

// MuteIcon stands for muting a repository or an org: a struck bell.
export function MuteIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M6 16.5V11a6 6 0 0 1 12 0v5.5l1.5 2H4.5z" />
      <path d="M10 20.5a2 2 0 0 0 4 0M3.5 3.5l17 17" />
    </Icon>
  )
}

// AssignIcon stands for an item assigned to the user.
export function AssignIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="10" cy="8.5" r="3.5" />
      <path d="M3.5 19.5a6.5 6.5 0 0 1 10.5-5.1M16 17.5l2 2 3.5-4" />
    </Icon>
  )
}

// UnassignIcon stands for taking the user off an item's assignees: a person with a minus.
export function UnassignIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="10" cy="8.5" r="3.5" />
      <path d="M3.5 19.5a6.5 6.5 0 0 1 10.5-5.1M16 17.5h5.5" />
    </Icon>
  )
}

// EyeOffIcon stands for taking the user off a pull request's reviewers: a struck eye.
export function EyeOffIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M9.9 5.7A9.8 9.8 0 0 1 12 5.5c6 0 9.5 6.5 9.5 6.5a17 17 0 0 1-2.4 3.2M6.3 7.3C3.9 8.9 2.5 12 2.5 12S6 18.5 12 18.5a9.3 9.3 0 0 0 4.7-1.3" />
      <path d="M10 10.1a2.75 2.75 0 0 0 3.9 3.9M3.5 3.5l17 17" />
    </Icon>
  )
}

// LinkIcon stands for an item's address on the web, such as to copy it.
export function LinkIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M10 13a5 5 0 0 0 7.5.5l3-3a5 5 0 0 0-7-7L11.8 5.2" />
      <path d="M14 11a5 5 0 0 0-7.5-.5l-3 3a5 5 0 0 0 7 7l1.7-1.7" />
    </Icon>
  )
}

// InboxIcon stands for what the inbox does with an item: a tray.
export function InboxIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M4 13.5l2.2-7.3A1.5 1.5 0 0 1 7.6 5h8.8a1.5 1.5 0 0 1 1.4 1.2l2.2 7.3" />
      <path d="M4 13.5V18a1.5 1.5 0 0 0 1.5 1.5h13A1.5 1.5 0 0 0 20 18v-4.5h-4.5l-1 2h-5l-1-2z" />
    </Icon>
  )
}

// ImportIcon stands for bringing prompts in from a file: an arrow into a tray.
export function ImportIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M12 4v10.5M7.5 10l4.5 4.5 4.5-4.5M4.5 15.5v2A2.5 2.5 0 0 0 7 20h10a2.5 2.5 0 0 0 2.5-2.5v-2" />
    </Icon>
  )
}

// ExportIcon stands for writing prompts out to a file: an arrow out of a tray.
export function ExportIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M12 14.5V4M7.5 8.5 12 4l4.5 4.5M4.5 15.5v2A2.5 2.5 0 0 0 7 20h10a2.5 2.5 0 0 0 2.5-2.5v-2" />
    </Icon>
  )
}

// HistoryIcon stands for bringing back something kept from before: a clock turning back.
export function HistoryIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M4.5 9.5A8 8 0 1 1 4 13M4.5 4.5v5h5M12 8v4l2.5 1.5" />
    </Icon>
  )
}

// ProjectIcon stands for a GitHub project: a board with columns of cards.
export function ProjectIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <rect x="3.5" y="3.5" width="17" height="17" rx="2.5" />
      <path d="M8 7.5v9M12 7.5v5M16 7.5v7" />
    </Icon>
  )
}

// SortIcon stands for the order of a list: an arrow up beside an arrow down.
export function SortIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M8 19V5M4.5 8.5 8 5l3.5 3.5M16 5v14M12.5 15.5 16 19l3.5-3.5" />
    </Icon>
  )
}

// ArrowDownIcon stands for commits to pull: an arrow down.
export function ArrowDownIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M12 5v14M6.5 13.5 12 19l5.5-5.5" />
    </Icon>
  )
}

// StopIcon stands for stopping something under way, and marks something that was stopped.
export function StopIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <rect x="6.5" y="6.5" width="11" height="11" rx="2" />
    </Icon>
  )
}

// InfoIcon marks a note that only informs.
export function InfoIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="12" cy="12" r="8.25" />
      <path d="M12 11v5.25M12 7.75v.25" />
    </Icon>
  )
}

// HelpIcon stands for a guide to what the window shows: a question mark in a circle.
export function HelpIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="12" cy="12" r="8.25" />
      <path d="M9.75 9.75a2.25 2.25 0 1 1 3.4 1.93c-.68.4-1.15.93-1.15 1.7v.37M12 16.25v.25" />
    </Icon>
  )
}

// TagIcon stands for a release: the version tag it pushes.
export function TagIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M4 5.5V11l8.5 8.5a1.5 1.5 0 0 0 2.1 0l4.9-4.9a1.5 1.5 0 0 0 0-2.1L11 4H5.5A1.5 1.5 0 0 0 4 5.5z" />
      <circle cx="8" cy="8" r="1.25" />
    </Icon>
  )
}

// AnchorIcon stands for the hooks: the pre-commit hook a repository's commits are held to.
export function AnchorIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="12" cy="5.5" r="2" />
      <path d="M12 7.5V20M8.5 11h7M5 13.5a7 7 0 0 0 14 0" />
    </Icon>
  )
}

// FlaskIcon stands for a script that runs tests: t3.json's test icon.
export function FlaskIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M9 3.5h6M10 3.5v5.75L4.9 18.4a1.5 1.5 0 0 0 1.3 2.35h11.6a1.5 1.5 0 0 0 1.3-2.35L14 9.25V3.5M7.25 14.5h9.5" />
    </Icon>
  )
}

// ChecklistIcon stands for a script that lints: t3.json's lint icon.
export function ChecklistIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M11 6.5h8.5M11 12h8.5M11 17.5h8.5M4.5 6.5l1.5 1.5 2.5-3M4.5 12l1.5 1.5 2.5-3M4.5 17.5l1.5 1.5 2.5-3" />
    </Icon>
  )
}

// BoxIcon stands for a script that builds: t3.json's build icon, the package it makes.
export function BoxIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M12 3.5l7.5 4.25v8.5L12 20.5l-7.5-4.25v-8.5zM4.5 7.75L12 12l7.5-4.25M12 12v8.5" />
    </Icon>
  )
}

// UpdateIcon stands for a new version of the app: an arrow coming down into a circle.
export function UpdateIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="12" cy="12" r="8.25" />
      <path d="M12 7.75v8M8.75 12.75 12 16l3.25-3.25" />
    </Icon>
  )
}

// AutopilotIcon stands for Autopilot and what its routines tell: a lightning bolt.
export function AutopilotIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M13.25 3.5 5.75 13.25h5.5l-1 7.25 7.5-9.75h-5.5z" />
    </Icon>
  )
}

// PauseIcon stands for Pause Autopilot: two bars.
export function PauseIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M9 5.5v13M15 5.5v13" />
    </Icon>
  )
}

// RoutineIcon stands for an Autopilot routine, which acts again each time its moment comes:
// a loop of two arrows.
export function RoutineIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="m17 2.75 3.25 3.25L17 9.25" />
      <path d="M3.75 11.25V10a4 4 0 0 1 4-4h12.5" />
      <path d="M7 21.25 3.75 18 7 14.75" />
      <path d="M20.25 12.75V14a4 4 0 0 1-4 4H3.75" />
    </Icon>
  )
}

// FolderIcon stands for a folder shown in Finder.
export function FolderIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M3.5 7A1.5 1.5 0 0 1 5 5.5h4.5l2 2.5H19a1.5 1.5 0 0 1 1.5 1.5V17a1.5 1.5 0 0 1-1.5 1.5H5A1.5 1.5 0 0 1 3.5 17z" />
    </Icon>
  )
}

// MergeIcon stands for merging a pull request: a branch joining its trunk.
export function MergeIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="6" cy="5.5" r="2.25" />
      <circle cx="6" cy="18.5" r="2.25" />
      <circle cx="18" cy="12" r="2.25" />
      <path d="M6 7.75v8.5M6 7.75c0 2.5 2 4.25 4.5 4.25h5.25" />
    </Icon>
  )
}

// BotIcon stands for a bot, in place of a person's face: a robot's head.
export function BotIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <rect x="5" y="8" width="14" height="11" rx="2.5" />
      <path d="M12 8V5M9.5 12.75v1.5M14.5 12.75v1.5M3 12.5v2.5M21 12.5v2.5" />
      <circle cx="12" cy="4" r="1" fill="currentColor" stroke="none" />
    </Icon>
  )
}

// HandIcon stands for an agent waiting on the user: a raised hand.
export function HandIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M8 13V6.5a1.5 1.5 0 0 1 3 0V12M11 11.5V5a1.5 1.5 0 0 1 3 0v6.5M14 11.5V6.5a1.5 1.5 0 0 1 3 0V14a6 6 0 0 1-6 6h-.5a6 6 0 0 1-4.6-2.15L4.6 15.1a1.5 1.5 0 0 1 2.3-1.9L8 14.5" />
    </Icon>
  )
}

// SparkIcon stands for a coding agent's version of a move: a four-pointed spark.
export function SparkIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M12 3.5l1.9 6.6 6.6 1.9-6.6 1.9L12 20.5l-1.9-6.6L3.5 12l6.6-1.9z" />
    </Icon>
  )
}

// RereviewIcon stands for a review to make again, since the author pushed: two arrows
// turning back on each other.
export function RereviewIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M4.5 12a7.5 7.5 0 0 1 13.2-4.9M19.5 4.5V8H16M19.5 12a7.5 7.5 0 0 1-13.2 4.9M4.5 19.5V16H8" />
    </Icon>
  )
}

// ConflictIcon stands for a merge conflict: two branches meeting at a bar across them.
export function ConflictIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="6" cy="5.5" r="2.25" />
      <circle cx="18" cy="5.5" r="2.25" />
      <circle cx="12" cy="18.5" r="2.25" />
      <path d="M6 7.75c0 3 6 3.5 6 8.5M18 7.75c0 3-6 3.5-6 8.5M8 12.5h8" />
    </Icon>
  )
}

// LockIcon marks a launch that starts read-only.
export function LockIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <rect x="5.5" y="10.5" width="13" height="9.5" rx="2" />
      <path d="M8.5 10.5V8a3.5 3.5 0 0 1 7 0v2.5" />
    </Icon>
  )
}

// UnlockIcon stands for releasing a lock: the lock with its shackle open.
export function UnlockIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <rect x="5.5" y="10.5" width="13" height="9.5" rx="2" />
      <path d="M8.5 10.5V8a3.5 3.5 0 0 1 6.85-1" />
    </Icon>
  )
}

// ArrowUpIcon stands for commits that aren't on GitHub yet: an arrow up.
export function ArrowUpIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M12 19V5M6.5 10.5 12 5l5.5 5.5" />
    </Icon>
  )
}

// GhostIcon marks a worktree whose folder is gone, which git still lists.
export function GhostIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M5.7 20.4v-9.6a6.3 6.3 0 0 1 12.6 0v9.6l-2.25-1.65-2.1 1.65L12 18.75l-1.95 1.65-2.1-1.65z" />
      <circle cx="9.6" cy="11.1" r="0.9" fill="currentColor" />
      <circle cx="14.4" cy="11.1" r="0.9" fill="currentColor" />
    </Icon>
  )
}

// ScissorsIcon stands for pruning: clearing what is left of something gone.
export function ScissorsIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="6.3" cy="6.9" r="2.7" />
      <circle cx="6.3" cy="17.1" r="2.7" />
      <path d="M8.7 8.4l10.8 9M8.7 15.6l10.8-9" />
    </Icon>
  )
}

// PullRequestClosedIcon stands for a pull request closed without merging: its branch
// crossed out.
export function PullRequestClosedIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="6" cy="6" r="2.25" />
      <circle cx="6" cy="18" r="2.25" />
      <circle cx="18" cy="18" r="2.25" />
      <path d="M6 8.25v7.5M18 15.75V12.5M15.5 4.5l5 5M20.5 4.5l-5 5" />
    </Icon>
  )
}

// IssueNotPlannedIcon stands for an issue closed without being done, as not planned or as a
// duplicate: a slash through its circle.
export function IssueNotPlannedIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="12" cy="12" r="8.25" />
      <path d="M6.2 17.8L17.8 6.2" />
    </Icon>
  )
}

// IssueClosedIcon stands for an issue that is done: a check in its circle.
export function IssueClosedIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle cx="12" cy="12" r="8.25" />
      <path d="M8.4 12.3l2.55 2.4 4.65-4.95" />
    </Icon>
  )
}
