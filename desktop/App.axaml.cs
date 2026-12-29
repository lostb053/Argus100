using Avalonia;
using Avalonia.Controls.ApplicationLifetimes;
using Avalonia.Markup.Xaml;
using Avalonia.Styling;

namespace Argus.Desktop;

public sealed class App : Application
{
    /// <summary>Raised when Windows went from dark to light, or back.</summary>
    public event Action? Recoloured;

    public override void Initialize()
    {
        AvaloniaXamlLoader.Load(this);
        Colour();
        ActualThemeVariantChanged += (_, _) =>
        {
            Colour();
            Recoloured?.Invoke();
        };
    }

    void Colour() => Palette.Use(ActualThemeVariant == ThemeVariant.Light, Resources);

    public override void OnFrameworkInitializationCompleted()
    {
        if (ApplicationLifetime is IClassicDesktopStyleApplicationLifetime desktop && Program.Page is { } page)
            desktop.MainWindow = new MainWindow(new Session(new AgentClient(page)));
        base.OnFrameworkInitializationCompleted();
    }
}
