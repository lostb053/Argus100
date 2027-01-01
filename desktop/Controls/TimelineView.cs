using System.Globalization;
using Avalonia;
using Avalonia.Automation;
using Avalonia.Controls;
using Avalonia.Input;
using Avalonia.Media;
using Avalonia.Media.Immutable;

namespace Argus.Desktop.Controls;

/// <summary>
/// The last day, week or month as a sound wave: loud where the machines were
/// busy, amber and red where something was wrong, with a dot for every update
/// and restart. Drag it to look back, or play it.
/// </summary>
public sealed class TimelineView : Control
{
    const double Middle = 26,
        Marks = 56,
        Words = 65,
        Side = 12;

    sealed class Paint
    {
        public readonly Ink Fine = new(Palette.SkyColor, Palette.GreenColor),
            Warned = new(Eye.Blend(Palette.AmberColor, Colors.White, 0.25), Palette.AmberColor),
            Bad = new(Eye.Blend(Palette.RedColor, Colors.White, 0.25), Palette.RedColor),
            Blind = new(Palette.GreyColor, Palette.GreyColor);
        public readonly IPen Needle = new ImmutablePen(Palette.InkMuted, 1),
            Ghost = new ImmutablePen(Palette.HairlineStrong, 1),
            Edge = new ImmutablePen(Palette.Surface1, 2),
            Focused = new ImmutablePen(Palette.Green, 1.5);
    }

    static readonly PerLook<Paint> Paints = new(() => new Paint());

    readonly Frames frames;
    Rewind? past;
    double knob = 1; // where it is drawn, from 0 to 1
    double grown; // the bars rise when they first appear
    double? pointed; // where the pointer is, from 0 to 1
    double swellAt,
        swell; // the bars around the pointer or the knob are higher
    bool held,
        focused;
    Glide? glide;

    // A way for the knob. Along it, everything is shown as it was then.
    sealed class Glide(double from, double to, double seconds, Action? then)
    {
        public double From => from;
        public double To => to;
        public Action? Then => then;
        public double Gone { get; set; }
        public double Share => seconds <= 0 ? 1 : Math.Min(1, Gone / seconds);
    }

    // A colour from top to bottom, bright until the knob and dim after it.
    sealed class Ink(Color top, Color bottom)
    {
        public readonly IImmutableBrush Bright = Upright(top, bottom, 1),
            Dim = Upright(top, bottom, 0.28);

        static ImmutableLinearGradientBrush Upright(Color top, Color bottom, double opacity) =>
            new(
                [new ImmutableGradientStop(0, top), new ImmutableGradientStop(1, bottom)],
                opacity,
                startPoint: new RelativePoint(0.5, 0, RelativeUnit.Relative),
                endPoint: new RelativePoint(0.5, 1, RelativeUnit.Relative)
            );
    }

    static Ink For(string level) =>
        level switch
        {
            "warn" => Paints.Value.Warned,
            "crit" or "down" => Paints.Value.Bad,
            "unknown" => Paints.Value.Blind,
            _ => Paints.Value.Fine,
        };

    public TimelineView()
    {
        Height = 82;
        ClipToBounds = false;
        Focusable = true;
        Cursor = new Cursor(StandardCursorType.Hand);
        frames = new Frames(Step);
        AutomationProperties.SetName(this, "Look back");
    }

    /// <summary>The time that is looked at, or null for now.</summary>
    public long? At { get; private set; }

    public bool Playing { get; private set; }

    /// <summary>Raised with every other time that is looked at.</summary>
    public event Action? Moved;

    /// <summary>Raised when playing starts and stops.</summary>
    public event Action? Played;

    /// <summary>Raised with what happened at the time where the knob arrives, and with nothing when it goes on.</summary>
    public event Action<IReadOnlyList<Happening>>? Reached;

    /// <summary>Where the knob is, for eyes that want to look at it.</summary>
    public Avalonia.Point Knob => new(X(knob), Middle);

    /// <summary>Shows another time, from now on. A look back at the same days goes on.</summary>
    public void Show(Rewind now)
    {
        var other = past is null || Math.Abs(past.Length - now.Length) > 600;
        if (!other && At is not null)
            return;
        past = now;
        if (other)
        {
            grown = Motion.Allowed ? 0 : 1;
            Stop();
            Put(1);
            frames.Start();
        }
        InvalidateVisual();
    }

    /// <summary>Goes to a time, or back to now.</summary>
    public void Go(long? at)
    {
        Stop();
        if (past is null)
            return;
        var to = at is { } t ? Share(t) : 1;
        Move(to, Math.Clamp(Math.Abs(to - knob) * 1.2, 0.25, 0.7), () => Arrive(at));
    }

    /// <summary>Goes through everything that happened, from where it is or else from the start.</summary>
    public void Play()
    {
        if (past is null || Playing)
            return;
        Stop();
        Playing = true;
        Played?.Invoke();
        if (At is null)
            Move(0, 0.6, Next);
        else
            Next();
    }

    public void Stop()
    {
        glide = null;
        if (!Playing)
            return;
        Playing = false;
        Played?.Invoke();
    }

    // Quickly through quiet times, with a rest at everything that happened.
    void Next()
    {
        if (past is null || !Playing)
            return;
        var moments = past.Moments();
        var now = At ?? past.End;
        var next = moments.Find(m => m[0].At > now);
        var to = next is null ? 1 : Share(next[0].At);
        var rest = Math.Clamp(24.0 / Math.Max(1, moments.Count), 0.5, 1.5);
        Move(
            to,
            Math.Clamp((to - knob) * 9, 0.3, 4),
            next is null
                ? Stop
                : () =>
                {
                    Reached?.Invoke(next);
                    glide = new Glide(knob, knob, rest, Next);
                }
        );
    }

    void Arrive(long? at)
    {
        if (past?.Moments().Find(m => m[0].At <= at && at <= m[^1].At) is { } m)
            Reached?.Invoke(m);
    }

    void Move(double to, double seconds, Action then)
    {
        glide = new Glide(knob, to, Motion.Allowed ? seconds : 0, then);
        frames.Start();
    }

    void Put(double to)
    {
        knob = Math.Clamp(to, 0, 1);
        long? at = past is null || knob >= 0.9985 ? null : past.Start + (long)Math.Round(knob * past.Length);
        InvalidateVisual();
        if (at == At)
            return;
        At = at;
        Reached?.Invoke([]);
        Moved?.Invoke();
    }

    bool Step(double seconds)
    {
        if (past is null)
            return false;
        grown = Math.Min(1, grown + seconds / 0.9);
        var wanted = held || Playing || pointed is not null ? 1.0 : 0;
        var there = held || Playing ? knob : pointed ?? swellAt;
        swellAt = swell < 0.05 ? there : swellAt + (there - swellAt) * Math.Min(1, seconds * 18);
        swell += (wanted - swell) * Math.Min(1, seconds * 9);
        if (Math.Abs(wanted - swell) < 0.01)
            swell = wanted;
        if (glide is { } g)
        {
            g.Gone += seconds;
            var t = g.Share;
            if (g.From != g.To)
                Put(g.From + (g.To - g.From) * (t < 0.5 ? 2 * t * t : 1 - 2 * (1 - t) * (1 - t)));
            if (t >= 1 && ReferenceEquals(glide, g))
            {
                glide = null;
                g.Then?.Invoke();
            }
        }
        InvalidateVisual();
        return glide is not null || grown < 1 || swell != wanted || swell > 0 && Math.Abs(there - swellAt) > 0.0005;
    }

    protected override void OnDetachedFromVisualTree(VisualTreeAttachmentEventArgs e)
    {
        base.OnDetachedFromVisualTree(e);
        Stop();
        frames.Stop();
        (held, pointed, swell) = (false, null, 0);
    }

    double Share(long at) => past is null ? 1 : Math.Clamp((at - past.Start) / (double)past.Length, 0, 1);

    double Wide => Math.Max(1, Bounds.Width - 2 * Side);

    double X(double share) => Side + share * Wide;

    double ShareAt(double x) => Math.Clamp((x - Side) / Wide, 0, 1);

    protected override void OnPointerPressed(PointerPressedEventArgs e)
    {
        base.OnPointerPressed(e);
        if (past is null || !e.GetCurrentPoint(this).Properties.IsLeftButtonPressed)
            return;
        Stop();
        held = true;
        e.Pointer.Capture(this);
        e.Handled = true;
        Focus(NavigationMethod.Pointer);
        Drag(e);
        frames.Start();
    }

    protected override void OnPointerMoved(PointerEventArgs e)
    {
        base.OnPointerMoved(e);
        pointed = ShareAt(e.GetPosition(this).X);
        if (held)
            Drag(e);
        frames.Start();
    }

    protected override void OnPointerReleased(PointerReleasedEventArgs e)
    {
        base.OnPointerReleased(e);
        if (!held)
            return;
        held = false;
        e.Pointer.Capture(null);
        e.Handled = true;
        frames.Start();
    }

    protected override void OnPointerCaptureLost(PointerCaptureLostEventArgs e)
    {
        base.OnPointerCaptureLost(e);
        held = false;
        frames.Start();
    }

    protected override void OnPointerExited(PointerEventArgs e)
    {
        base.OnPointerExited(e);
        pointed = null;
        frames.Start();
    }

    // Close to something that happened, it goes exactly there.
    void Drag(PointerEventArgs e)
    {
        var (to, before) = (ShareAt(e.GetPosition(this).X), At);
        var near = Nearest(to);
        Put(near is null ? to : Share(near.At));
        if (near is not null && At != before)
            Arrive(At);
    }

    Happening? Nearest(double share)
    {
        var e = past?.Events.MinBy(e => Math.Abs(Share(e.At) - share));
        return e is not null && Math.Abs(Share(e.At) - share) * Wide < 4 ? e : null;
    }

    protected override void OnKeyDown(KeyEventArgs e)
    {
        base.OnKeyDown(e);
        if (past is null)
            return;
        var now = At ?? past.End;
        var moments = past.Moments().ConvertAll(m => m[0].At);
        switch (e.Key)
        {
            case Key.Left:
                Go(moments.FindLast(at => at < now) is > 0 and var before ? before : past.Start);
                break;
            case Key.Right:
                Go(moments.Find(at => at > now) is > 0 and var after ? after : null);
                break;
            case Key.Home:
                Go(past.Start);
                break;
            case Key.End:
                Go(null);
                break;
            case Key.Space when Playing:
                Stop();
                break;
            case Key.Space:
                Play();
                break;
            default:
                return;
        }
        e.Handled = true;
    }

    protected override void OnGotFocus(FocusChangedEventArgs e)
    {
        base.OnGotFocus(e);
        focused = e.NavigationMethod is NavigationMethod.Tab or NavigationMethod.Directional;
        InvalidateVisual();
    }

    protected override void OnLostFocus(FocusChangedEventArgs e)
    {
        base.OnLostFocus(e);
        focused = false;
        InvalidateVisual();
    }

    public override void Render(DrawingContext c)
    {
        c.FillRectangle(Brushes.Transparent, new Rect(Bounds.Size)); // so all of it notices the pointer
        if (past is null)
            return;
        Bars(c);
        Times(c);
        foreach (var e in past.Events)
            if (e.Kind is "restart" or "update")
                c.DrawEllipse(Share(e.At) <= knob ? Palette.Sky : Palette.HairlineStrong, null, new(X(Share(e.At)), Marks), 2.5, 2.5);
        if (pointed is { } p && !held)
            Point(c, p);
        DrawKnob(c);
    }

    void Bars(DrawingContext c)
    {
        var steps = past!.Steps;
        var thick = Math.Max(1.5, Wide / steps.Count * 0.6);
        for (var i = 0; i < steps.Count; i++)
        {
            var share = (i + 0.5) / steps.Count;
            var level = steps[i].Level;
            var high =
                level == "unknown"
                    ? 2
                    : 4
                        + 36 * Math.Pow(Math.Clamp(steps[i].Load ?? 0, 0, 100) / 100, 0.7)
                        + (
                            level is "crit" or "down" ? 9
                            : level == "warn" ? 5
                            : 0
                        );
            if (swell > 0 && level != "unknown")
            {
                var far = (share - swellAt) * Wide / 26;
                high *= 1 + 0.45 * swell * Math.Exp(-far * far);
            }
            // They rise from left to right.
            var up = 1 - Math.Clamp(grown * 2 - share, 0, 1);
            high = Math.Min(2 * Middle - 2, high * (1 - up * up * up));
            if (high < 0.5)
                continue;
            var ink = For(level);
            c.DrawRectangle(share <= knob ? ink.Bright : ink.Dim, null, new Rect(X(share) - thick / 2, Middle - high / 2, thick, high), thick / 2, thick / 2);
        }
    }

    // Full hours, days or weeks, whatever leaves room to read them.
    void Times(DrawingContext c)
    {
        var days = past!.Length / 86400.0;
        var from = past.From.ToLocalTime();
        var (every, format) =
            days <= 1.1 ? (TimeSpan.FromHours(Wide > 520 ? 3 : 6), "HH:mm")
            : days <= 7.1 ? (TimeSpan.FromDays(1), "ddd")
            : (TimeSpan.FromDays(Wide > 520 ? 5 : 10), "d MMM");
        var at = new DateTimeOffset(from.Date, from.Offset);
        while (at <= from)
            at += every;
        for (; at < past.To; at += every)
        {
            var text = Label(at.ToString(format, CultureInfo.InvariantCulture), Palette.InkTertiary);
            var x = X(Share(at.ToUnixTimeSeconds())) - text.Width / 2;
            if (x >= 0 && x + text.Width <= Bounds.Width)
                c.DrawText(text, new(x, Words));
        }
    }

    // What is under the pointer: the time, and what happened there.
    void Point(DrawingContext c, double share)
    {
        var e = Nearest(share);
        var at = e?.At ?? past!.Start + (long)(share * past.Length);
        var x = X(Share(at));
        c.DrawLine(Paints.Value.Ghost, new(x, 2), new(x, Marks));
        var when = Text.Clock(DateTimeOffset.FromUnixTimeSeconds(at).ToLocalTime(), past!.Length / 86400.0);
        var text = Label(e is null ? when : $"{when}   {e.Title}: {e.Says}", Palette.Ink);
        text.MaxTextWidth = Math.Max(1, Bounds.Width - 16);
        text.MaxLineCount = 1;
        text.Trimming = TextTrimming.CharacterEllipsis;
        var box = new Rect(
            Math.Clamp(x - text.Width / 2 - 8, 0, Math.Max(0, Bounds.Width - text.Width - 16)),
            -text.Height - 12,
            text.Width + 16,
            text.Height + 8
        );
        c.DrawRectangle(Palette.Surface3, Paints.Value.Ghost, box, 6, 6);
        c.DrawText(text, new(box.X + 8, box.Y + 4));
    }

    // An eye in the colour of that time.
    void DrawKnob(DrawingContext c)
    {
        var at = Knob;
        c.DrawLine(Paints.Value.Needle, new(at.X, 0), new(at.X, Marks));
        var r = held ? 11 : 9.5;
        if (focused)
            c.DrawEllipse(null, Paints.Value.Focused, at, r + 4, r + 4);
        c.DrawEllipse(For(past!.Steps[Math.Min(past.Steps.Count - 1, (int)(knob * past.Steps.Count))].Level).Bright, Paints.Value.Edge, at, r, r);
        c.DrawEllipse(Palette.Surface1, null, at, r * 0.6, r * 0.6);
        // It looks where it is going.
        var look = glide is { } g && g.From != g.To ? Math.Sign(g.To - g.From) * 1.6 : 0;
        c.DrawEllipse(Palette.Ink, null, at + new Vector(look, 0), r * 0.28, r * 0.28);
    }

    static FormattedText Label(string s, IBrush brush) =>
        new(s, CultureInfo.CurrentCulture, FlowDirection.LeftToRight, new Typeface("fonts:Inter#Inter"), 12, brush);
}
