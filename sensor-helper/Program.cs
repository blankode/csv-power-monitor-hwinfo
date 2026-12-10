using System.Text.Json;
using LibreHardwareMonitor.Hardware;

// Only the saved stdout writer emits protocol messages. No sockets or controls.
var protocol = Console.Out;
Console.SetOut(Console.Error);
var computer = new Computer
{
    IsCpuEnabled = true,
    IsGpuEnabled = true,
    IsMemoryEnabled = true,
    IsMotherboardEnabled = true,
    IsStorageEnabled = true,
    IsPsuEnabled = true
};
void Reply(object message) { protocol.WriteLine(JsonSerializer.Serialize(message)); protocol.Flush(); }
try
{
    computer.Open();
    while (Console.ReadLine() is { } request)
    {
        if (request != "read") break;
        try
        {
            var sensors = new List<object>();
            foreach (var hardware in computer.Hardware) ReadHardware(hardware, sensors);
            Reply(new { Children = sensors });
        }
        catch (Exception ex) { Reply(new { Error = ex.Message }); }
    }
}
catch (Exception ex) { Reply(new { Error = ex.Message }); }
finally { try { computer.Close(); } catch { } }

static void ReadHardware(IHardware hardware, List<object> sensors)
{
    hardware.Update();
    foreach (var s in hardware.Sensors)
    {
        if (s.SensorType != SensorType.Power || s.Value is not float value || !float.IsFinite(value) || value < 0) continue;
        sensors.Add(new { Text = s.Name, SensorID = s.Identifier.ToString(), Type = "Power", RawValue = value });
    }
    foreach (var child in hardware.SubHardware) ReadHardware(child, sensors);
}
