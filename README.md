# Thermalright LCD Phantom spirit 120 digital

Hello User,

This daemon (controller) has been designed to give support for your Thermalright Phantom Spirit 120 digital in Linux OS. This version supports most of the distributions that use the traditional paths where the metrics can be found. After looking on the web for a controller there were not any existent controller for this specific LCD; only one repository was found with a controller supporting other kind of LCDs but not this specific one. 

The project is written in Go due to its practicality, error handling, low memory consumption, speed, and single-binary compilation option; in the current version 1.0, you will find an organized structure. Let's start with the installation.

## Installation

Find the installation script inside the Scripts folder; this script, named install.sh, will be in charge of building the controller binary. Make sure after you cloned this repository the file structure is correct and you are in root project directory to run the script, finally make sure you have Go installed on your machine. 

Make the installer executable so you can invoke it directly; use “chmod +x scripts/install.sh”; this line must exit with 0; then check the file is executable with “ls -l scripts/install.sh”. This line must show x for executable. 

Execute the script as a normal user; run “./scripts/install.sh”, notice that you will be prompted to input your user password; this is to create the needed rules for the daemon to write and access the LCD; for more information about rules, check “deploy/60-thermalright-lcd.rules”; after the script is installed, the daemon should be running.

To verify, use “systemctl status tr-lcd.service”; you might see active (running); this means the daemon is working. If the LCD is not working, try logging out and logging back in or start a new login session. 

## Notes
This Version must support Nvidia and AMD GPU. However, it was tested with a Nvidia GPU.  

This version was built and tested in arch based Linux, and has not been tested in any other distribution.

Run the script as a normal user; do not use Sudo. 

We expect to release version 2.0, which will implement a UI (user interface) to change colors and configuration to personalize your LCD display.
