import { Bell, ChevronDown } from "lucide-react";

import { useFollowTopics, useTopicFollowing, type TopicNews } from "@/api/portal/hooks/projectTopics";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuLabel, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { whyNot } from "@/lib/discussion";
import { toast } from "@/lib/toast";

const CHOICES: { value: TopicNews; label: string; short: string; hint: string }[] = [
  { value: "all", label: "Every new topic", short: "every new topic", hint: "And replies to topics you started or replied to" },
  { value: "mine", label: "Only topics you take part in", short: "your topics", hint: "Replies to topics you started or replied to, and messages that name you" },
];

/** What of the discussions of this project reaches the reader's Inbox. */
export function NewsMenu({ project }: { project: string }) {
  const { data } = useTopicFollowing(project);
  const follow = useFollowTopics(project);
  if (!data) return null;
  const change = (news: string) => follow.mutate(news as TopicNews, { onError: (e) => toast({ text: `It was not changed: ${whyNot(e)}` }) });
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button type="button" variant="ghost" disabled={follow.isPending}><Bell aria-hidden />Notify me: {CHOICES.find((c) => c.value === data.news)!.short}<ChevronDown aria-hidden className="size-3.5" /></Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-76">
        <DropdownMenuLabel className="text-xs font-semibold text-muted-foreground">What you are told in your Inbox</DropdownMenuLabel>
        <DropdownMenuRadioGroup value={data.news} onValueChange={change}>
          {CHOICES.map((c) => (
            <DropdownMenuRadioItem key={c.value} value={c.value}>
              <span className="min-w-0 flex-1"><span className="block font-medium">{c.label}</span><span className="block text-xs text-muted-foreground">{c.hint}</span></span>
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
